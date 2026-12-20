//go:build db_integration

package runner

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/jackc/pgx/v5"
)

// The daemon's sweep and a REPL share the database, not the thread locks. The sweep reaches the
// REPL's approved call while it runs: its unknown answer stands, the REPL's result is not stored,
// and the REPL's turn goes on.
func TestASweepInAnotherProcessLeavesTheCallOneAnswer(t *testing.T) {
	pool := migratedRunnerPool(t)
	c := newContinuation(t, pool, nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "done"))
	daemon, _, _ := newParkIntegrationRunnerFor(t, pool, agenttest.NewFakeClient(), nil)
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	c.during = func() {
		if _, err := daemon.settleStaleRecords(ownerCtx(), time.Now()); err != nil {
			t.Errorf("daemon sweep: %v", err)
		}
		if got := c.status(tokens["G"]); got != string(toolapprovals.StatusUnknown) {
			t.Errorf("record after the sweep = %s, want unknown", got)
		}
	}
	_, reqs := c.next(c.r)
	answers := toolAnswers(t, pool, c.convID, "G")
	if len(answers) != 1 || answers[0] != unknownText("skill_manage", gatedBrief) {
		t.Fatalf("G's tool turns = %q, want the sweep's answer alone", answers)
	}
	if len(reqs) != 1 || c.ran.Load() != 1 || c.status(tokens["G"]) != string(toolapprovals.StatusUnknown) {
		t.Fatalf("model calls = %d, ran = %d, record = %s; want 1, 1, unknown", len(reqs), c.ran.Load(), c.status(tokens["G"]))
	}
	// The REPL's own turn still reads what the call did.
	if got := lastToolMessage(reqs[0], "G"); !strings.Contains(got, "ran skill_manage") {
		t.Fatalf("G's message in the turn's request = %q, want the real result", got)
	}
}

// An executed call's result can exceed the turn cap. It spills with its record's move, and a move
// that lost writes neither a row nor a file.
func TestAParkedOutcomeSpillsAndALostMoveWritesNothing(t *testing.T) {
	pool := migratedRunnerPool(t)
	c := newContinuation(t, pool, nil, []llm.ToolCall{callG})
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	open, err := c.store.Open(ownerCtx(), localIdentityID, c.convID)
	if err != nil || len(open) != 1 {
		t.Fatalf("open records = %+v, %v", open, err)
	}
	rec := open[0]
	if err := c.store.Transition(ownerCtx(), localIdentityID, rec.ID, toolapprovals.StatusAccepted, toolapprovals.StatusRunning); err != nil {
		t.Fatal(err)
	}
	result := func(fill string) conversations.AppendTurnParams {
		return conversations.AppendTurnParams{
			ConversationID: c.convID, Role: llm.RoleTool, ToolCallID: "G", Content: strings.Repeat(fill, 70000),
		}
	}
	if err := c.r.resumeCommitter.CommitParkedOutcome(ownerCtx(), rec.ID, toolapprovals.StatusRunning, toolapprovals.StatusDone, toolapprovals.CallSucceeded, result("r")); err != nil {
		t.Fatalf("winning move: %v", err)
	}
	err = c.r.resumeCommitter.CommitParkedOutcome(ownerCtx(), rec.ID, toolapprovals.StatusRunning, toolapprovals.StatusUnknown, toolapprovals.CallSucceeded, result("u"))
	if !errors.Is(err, toolapprovals.ErrUnavailable) {
		t.Fatalf("losing move = %v, want ErrUnavailable", err)
	}
	var sidecars []string
	asOwner(t, pool, localIdentityID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ownerCtx(), `SELECT coalesce(content_sidecar_path, '') FROM aura.conversation_turns
			WHERE conversation_id = $1 AND role = 'tool' AND tool_call_id = 'G'`, c.convID)
		if err != nil {
			return err
		}
		sidecars, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if len(sidecars) != 1 || sidecars[0] == "" {
		t.Fatalf("G's tool turns' sidecars = %q, want one spilled turn", sidecars)
	}
	files, err := os.ReadDir(filepath.Dir(sidecars[0]))
	if err != nil || len(files) != 1 {
		t.Fatalf("sidecar dir = %v, %v; want the winner's file alone", files, err)
	}
	if body, err := os.ReadFile(sidecars[0]); err != nil || !strings.HasPrefix(string(body), "rrr") {
		t.Fatalf("sidecar = %.10q, %v; want the winning result", body, err)
	}
	if got := c.status(tokens["G"]); got != string(toolapprovals.StatusDone) {
		t.Fatalf("record = %s, want done", got)
	}
}
