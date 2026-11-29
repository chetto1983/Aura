//go:build db_integration

package runner

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/jackc/pgx/v5/pgxpool"
)

// sendCall is a WhatsApp send, which parks as a message draft for review.
var sendCall = agenttest.MakeToolCall("S", "whatsapp__send_message", `{"recipient":"12345","message":"ciao"}`)

// newDraftContinuation is newContinuation with the WhatsApp send mounted and the draft store wired.
func newDraftContinuation(t *testing.T, pool *pgxpool.Pool, calls []llm.ToolCall, rounds ...agenttest.FakeTurn) *continuation {
	t.Helper()
	send := &parkFixtureTool{spec: tools.Spec{
		Name: "whatsapp__send_message", Summary: "send", Description: "send", Parameters: json.RawMessage(`{"type":"object"}`),
		TrustedRecipeSource: "recipe:whatsapp", TrustedRecipeTool: "send_message", Mutating: true, Destructive: true,
	}}
	c := newContinuation(t, pool, []tools.Tool{send}, calls, rounds...)
	c.r.messageDrafts = messagedrafts.NewStore(pool)
	t.Cleanup(func() { c.exec(`DELETE FROM aura.message_drafts WHERE conversation_id=$1`, c.convID) })
	return c
}

func (c *continuation) expireDrafts() {
	c.exec(`UPDATE aura.message_drafts SET expires_at = now() - interval '1 minute' WHERE conversation_id=$1`, c.convID)
}

// wake delivers a shell steer and returns the model calls it made.
func (c *continuation) wake(store *steer.PostgresStore) int {
	c.t.Helper()
	calls := c.modelCalls()
	if _, err := drain(c.r.WakeWithSteer(ownerCtx(), c.convID, store, steer.SourceShell, "the export completed")); err != nil {
		c.t.Fatalf("wake: %v", err)
	}
	return c.modelCalls() - calls
}

// A draft left unreviewed, then a newer turn that parked G: the draft's expired answer would land
// behind G's turn, which would never be ready again. It stays unanswered while G is open.
func TestAnExpiredDraftBehindANewerParkedTurnLeavesItReady(t *testing.T) {
	c := newDraftContinuation(t, migratedRunnerPool(t), []llm.ToolCall{sendCall},
		agenttest.ToolCallTurn(callG), agenttest.TextChunks("stop", "done"))
	store := c.withSteer(time.Hour)
	if _, err := drain(c.r.Turn(ownerCtx(), c.convID, new("send it"))); err != nil {
		t.Fatal(err)
	}
	tokens := c.park()
	c.expireDrafts()
	if n := c.wake(store); n != 0 {
		t.Fatalf("the wake made %d model calls behind the parked turn, want none", n)
	}
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	_, reqs := c.next(c.r)
	if len(reqs) != 1 || c.ran.Load() != 1 || c.status(tokens["G"]) != string(toolapprovals.StatusDone) {
		t.Fatalf("model calls = %d, ran = %d, record = %s; want 1, 1, done", len(reqs), c.ran.Load(), c.status(tokens["G"]))
	}
}

// The expired draft of the parked turn itself is answered: it is one of the turn's cards, which
// then becomes ready.
func TestAnExpiredDraftOfTheParkedTurnIsAnswered(t *testing.T) {
	c := newDraftContinuation(t, migratedRunnerPool(t), []llm.ToolCall{sendCall, callG}, agenttest.TextChunks("stop", "done"))
	store := c.withSteer(time.Hour)
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	c.expireDrafts()
	if n := c.wake(store); n != 0 {
		t.Fatalf("the wake made %d model calls behind the parked turn, want none", n)
	}
	_, reqs := c.next(c.r)
	if len(reqs) != 1 || c.status(tokens["G"]) != string(toolapprovals.StatusDone) ||
		!strings.Contains(requestText(reqs[0]), "message review expired without sending") {
		t.Fatalf("model calls = %d, record = %s; want the turn run with the draft answered as expired", len(reqs), c.status(tokens["G"]))
	}
}

// A review pause whose draft row is gone can send nothing, and holds no wake.
func TestAMissingDraftHoldsNothing(t *testing.T) {
	c := newDraftContinuation(t, migratedRunnerPool(t), []llm.ToolCall{sendCall}, agenttest.TextChunks("stop", "ok"))
	store := c.withSteer(time.Hour)
	if _, err := drain(c.r.Turn(ownerCtx(), c.convID, new("send it"))); err != nil {
		t.Fatal(err)
	}
	c.exec(`DELETE FROM aura.message_drafts WHERE conversation_id=$1`, c.convID)
	if n := c.wake(store); n != 1 {
		t.Fatalf("the wake made %d model calls behind a missing draft, want one", n)
	}
}
