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
	"github.com/jackc/pgx/v5/pgtype"
)

// withSteer wires the real steer queue as chat_boot does, with the steer TTL set on its Config (P16).
func (c *continuation) withSteer(ttl time.Duration) *steer.PostgresStore {
	store := steer.NewPostgresStore(c.pool, steer.Config{Max: 8, MaxBytes: 16384, SteerTTL: ttl, DelegationResultTTL: ttl})
	c.r.steer, c.r.steerHold = store, store
	return store
}

// steerExpiry is the expiry of the conversation's queued steer whose body is text.
func (c *continuation) steerExpiry(text string) pgtype.Timestamptz {
	c.t.Helper()
	var at pgtype.Timestamptz
	if err := c.pool.QueryRow(ownerCtx(), `SELECT expires_at FROM aura.steer_queue WHERE conversation_id=$1 AND body=$2`,
		c.convID, text).Scan(&at); err != nil {
		c.t.Fatalf("read the steer %q: %v", text, err)
	}
	return at
}

func (c *continuation) modelCalls() int { return len(c.client.RecordedRequests()) }

// landsAfter reports whether text comes after callID's result, in its message or a later one: a
// drained steer joins the last message when that is a tool result (llm_agent_steer.go,
// "tool_result_append").
func landsAfter(req llm.Request, callID, result, text string) bool {
	for i, m := range req.Messages {
		if m.Role != llm.RoleTool || m.ToolCallID != callID {
			continue
		}
		var after strings.Builder
		for _, later := range req.Messages[i:] {
			after.WriteString(later.Content)
		}
		at := strings.Index(after.String(), result)
		return at >= 0 && strings.Contains(after.String()[at:], text)
	}
	return false
}

// Review Focus 5: a background completion while a card is pending runs no turn; its steer waits
// held, and the ready continuation delivers it after the approved result.
func TestWakeWithAnOpenParkedTurnRunsNothing(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "ok"))
	store := c.withSteer(time.Hour)
	tokens := c.park()
	calls := c.modelCalls()
	if _, err := drain(c.r.WakeWithSteer(ownerCtx(), c.convID, store, steer.SourceShell, "the build finished")); err != nil {
		t.Fatal(err)
	}
	if c.modelCalls() != calls || c.ran.Load() != 0 {
		t.Fatalf("the wake ran %d model calls and %d tools, want none", c.modelCalls()-calls, c.ran.Load())
	}
	if at := c.steerExpiry("the build finished"); at.Valid {
		t.Fatalf("the queued steer expires at %v, want it held", at.Time)
	}
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	_, reqs := c.next(c.r)
	assertRequestValid(t, reqs[0])
	if got := lastToolMessage(reqs[0], "G"); c.ran.Load() != 1 || !landsAfter(reqs[0], "G", "ran skill_manage", "the build finished") {
		t.Fatalf("ran = %d, G = %q; want G run and the steer after its result", c.ran.Load(), got)
	}
}

// A completion pushed while the park round's sibling runs is not drained by the round's leftover
// delivery: no follow-on turn, the cards stay pending, and the ready continuation reads it.
func TestRuntimeLeftoverSteerDuringAPendingCardIsKept(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callA, callG}, agenttest.TextChunks("stop", "ok"))
	store := c.withSteer(time.Hour)
	read, _ := c.r.registry.Get("read_notes")
	read.(*parkFixtureTool).onRun = func() {
		if err := store.Push(c.convID, steer.SourceShell, "the export completed"); err != nil {
			t.Errorf("push: %v", err)
		}
	}
	tokens := c.park()
	if c.modelCalls() != 1 {
		t.Fatalf("model calls = %d, want the park round's alone", c.modelCalls())
	}
	if c.status(tokens["G"]) != string(toolapprovals.StatusPending) {
		t.Fatalf("G = %s, want pending", c.status(tokens["G"]))
	}
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	_, reqs := c.next(c.r)
	if !strings.Contains(requestText(reqs[0]), "the export completed") {
		t.Fatal("the ready continuation did not deliver the held steer")
	}
}

// A draft card has no record, and a wake must still wait behind it (measured 2026-11-29, draft
// proof D2/D3): the turn it would run answers the draft's call with the crash stand-in and drops
// the send's own result. The steer waits held and lands after the review, whose claim gives it
// its clock back.
func TestWakeBehindAPendingDraftRunsNothing(t *testing.T) {
	pool := migratedRunnerPool(t)
	send := &parkFixtureTool{spec: tools.Spec{
		Name: "whatsapp__send_message", Summary: "send", Description: "send", Parameters: json.RawMessage(`{"type":"object"}`),
		TrustedRecipeSource: "recipe:whatsapp", TrustedRecipeTool: "send_message", Mutating: true, Destructive: true,
	}}
	c := newContinuation(t, pool, []tools.Tool{send},
		[]llm.ToolCall{agenttest.MakeToolCall("S", "whatsapp__send_message", `{"recipient":"12345","message":"ciao"}`)},
		agenttest.TextChunks("stop", "ok"))
	c.r.messageDrafts = messagedrafts.NewStore(pool)
	t.Cleanup(func() { c.exec(`DELETE FROM aura.message_drafts WHERE conversation_id=$1`, c.convID) })
	store := c.withSteer(time.Hour)
	if _, err := drain(c.r.Turn(ownerCtx(), c.convID, new("send it"))); err != nil {
		t.Fatal(err)
	}
	calls := c.modelCalls()
	if _, err := drain(c.r.WakeWithSteer(ownerCtx(), c.convID, store, steer.SourceShell, "the export completed")); err != nil {
		t.Fatal(err)
	}
	if n := c.modelCalls() - calls; n != 0 {
		t.Fatalf("the wake made %d model calls with a draft waiting, want none", n)
	}
	if at := c.steerExpiry("the export completed"); at.Valid {
		t.Fatalf("the steer expires at %v, want it held behind the draft", at.Time)
	}
	drafts, err := c.r.ListMessageDrafts(ownerCtx(), c.convID)
	if err != nil || len(drafts) != 1 {
		t.Fatalf("drafts = %+v, %v", drafts, err)
	}
	if _, err := c.r.ResolveMessageDraft(ownerCtx(), drafts[0].ID, "decline", nil); err != nil {
		t.Fatal(err)
	}
	if at := c.steerExpiry("the export completed"); !at.Valid {
		t.Fatal("the review released nothing: the steer still waits with no expiry")
	}
	_, reqs := c.next(c.r)
	if len(reqs) != 1 || !strings.Contains(requestText(reqs[0]), "the export completed") ||
		strings.Contains(requestText(reqs[0]), "previous result unknown") {
		t.Fatalf("after the review: %d model calls, request %s; want the steer and the draft's own answer", len(reqs), requestText(reqs[0]))
	}
}

// A draft that expired unanswered can send nothing, while its card waits for the 48 h pause sweep.
// A wake answers it as expired first, so the model reads that nothing was sent, not the crash
// stand-in, and runs.
func TestWakeBehindAnExpiredDraftRuns(t *testing.T) {
	pool := migratedRunnerPool(t)
	send := &parkFixtureTool{spec: tools.Spec{
		Name: "whatsapp__send_message", Summary: "send", Description: "send", Parameters: json.RawMessage(`{"type":"object"}`),
		TrustedRecipeSource: "recipe:whatsapp", TrustedRecipeTool: "send_message", Mutating: true, Destructive: true,
	}}
	c := newContinuation(t, pool, []tools.Tool{send},
		[]llm.ToolCall{agenttest.MakeToolCall("S", "whatsapp__send_message", `{"recipient":"12345","message":"ciao"}`)},
		agenttest.TextChunks("stop", "ok"))
	c.r.messageDrafts = messagedrafts.NewStore(pool)
	t.Cleanup(func() { c.exec(`DELETE FROM aura.message_drafts WHERE conversation_id=$1`, c.convID) })
	store := c.withSteer(time.Hour)
	if _, err := drain(c.r.Turn(ownerCtx(), c.convID, new("send it"))); err != nil {
		t.Fatal(err)
	}
	c.exec(`UPDATE aura.message_drafts SET expires_at = now() - interval '1 minute' WHERE conversation_id=$1`, c.convID)
	calls := c.modelCalls()
	if _, err := drain(c.r.WakeWithSteer(ownerCtx(), c.convID, store, steer.SourceShell, "the export completed")); err != nil {
		t.Fatal(err)
	}
	if n := c.modelCalls() - calls; n != 1 {
		t.Fatalf("the wake made %d model calls behind an expired draft, want one", n)
	}
	reqs := c.client.RecordedRequests()
	got := requestText(reqs[len(reqs)-1])
	if !strings.Contains(got, "message review expired without sending") || !strings.Contains(got, "the export completed") ||
		strings.Contains(got, "previous result unknown") {
		t.Fatalf("request = %s, want the draft answered as expired and the steer", got)
	}
	if drafts, err := c.r.ListMessageDrafts(ownerCtx(), c.convID); err != nil || len(drafts) != 0 {
		t.Fatalf("drafts = %+v, %v; want the card closed", drafts, err)
	}
}

// A steer that outlives its TTL behind the parked turn is held by the sweep, writes no trace, and
// leaves the parked turn the tail; its clock restarts when the turn closes.
func TestDeferredSteerOutlivingItsTTLDoesNotBreakTheParkedTurn(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "ok"))
	store := c.withSteer(time.Hour)
	c.r.steer = nil // nothing drains it, so the release is what the test reads
	tokens := c.park()
	if err := store.Push(c.convID, "cockpit", "also archive the old ones"); err != nil {
		t.Fatal(err)
	}
	c.exec(`UPDATE aura.steer_queue SET expires_at = now() - interval '1 minute' WHERE conversation_id=$1`, c.convID)
	head := c.latestSeq()
	if n, err := steer.NewSweeper(c.pool, c.conv).ExpireDue(ownerCtx(), time.Now(), 10); err != nil || n != 0 {
		t.Fatalf("ExpireDue = %d, %v; want the steer held, not expired", n, err)
	}
	if c.latestSeq() != head || c.steerExpiry("also archive the old ones").Valid {
		t.Fatalf("head %d -> %d, expiry %v; want no trace and the steer held", head, c.latestSeq(), c.steerExpiry("also archive the old ones"))
	}
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	closed := time.Now()
	c.next(c.r)
	if c.ran.Load() != 1 {
		t.Fatalf("ran = %d, want G once", c.ran.Load())
	}
	if at := c.steerExpiry("also archive the old ones"); !at.Valid || at.Time.Before(closed.Add(59*time.Minute)) {
		t.Fatalf("after the close the steer expires at %v, want its TTL from the close (%v)", at, closed)
	}
}

// The sweep closing a lapsed accepted call gives the held steer its TTL back; no turn runs.
func TestReleaseAfterASweepCloseStartsTheClock(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG})
	store := c.withSteer(time.Hour)
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	if err := store.Push(c.convID, "cockpit", "and the logs"); err != nil {
		t.Fatal(err)
	}
	if err := store.Hold(ownerCtx(), c.convID); err != nil {
		t.Fatal(err)
	}
	c.exec(`UPDATE aura.tool_approvals SET decided_at = now() - interval '31 minutes' WHERE pause_token=$1`, tokens["G"])
	calls := c.modelCalls()
	if n, err := c.r.settleStaleRecords(ownerCtx(), time.Now()); err != nil || n != 1 {
		t.Fatalf("settleStaleRecords = %d, %v; want one", n, err)
	}
	if at := c.steerExpiry("and the logs"); !at.Valid || at.Time.Sub(time.Now().Add(time.Hour)).Abs() > time.Minute {
		t.Fatalf("expiry after the close = %v, want about an hour from now", at)
	}
	if c.modelCalls() != calls || c.ran.Load() != 0 {
		t.Fatalf("the close ran %d model calls and %d tools, want none", c.modelCalls()-calls, c.ran.Load())
	}
}

// A record left running by a restart mid-call, with no turn coming, is recovered by one expiry
// sweep: the call is answered as unknown, nothing runs it again, and the held steer gets its TTL
// back (final review A, Important 1).
func TestTheExpirySweepRecoversARunningCallNoTurnReaches(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG})
	store := c.withSteer(time.Hour)
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	if err := c.store.Transition(ownerCtx(), localIdentityID, c.recordOf("G").ID, toolapprovals.StatusAccepted, toolapprovals.StatusRunning); err != nil {
		t.Fatal(err)
	}
	if err := store.Push(c.convID, "cockpit", "and the logs"); err != nil {
		t.Fatal(err)
	}
	if err := store.Hold(ownerCtx(), c.convID); err != nil {
		t.Fatal(err)
	}
	calls := c.modelCalls()
	if _, err := c.r.ExpirePendingApprovals(ownerCtx(), time.Now().Add(-48*time.Hour), 10); err != nil {
		t.Fatal(err)
	}
	if got := c.status(tokens["G"]); got != string(toolapprovals.StatusUnknown) {
		t.Fatalf("record = %s, want unknown", got)
	}
	if answers := toolAnswers(t, c.pool, c.convID, "G"); len(answers) != 1 || answers[0] != unknownText("skill_manage", gatedBrief) {
		t.Fatalf("G's answers = %q, want the unknown text once", answers)
	}
	if at := c.steerExpiry("and the logs"); !at.Valid || at.Time.Sub(time.Now().Add(time.Hour)).Abs() > time.Minute {
		t.Fatalf("expiry after the sweep = %v, want about an hour from now", at)
	}
	if c.modelCalls() != calls || c.ran.Load() != 0 {
		t.Fatalf("the sweep ran %d model calls and %d tools, want none", c.modelCalls()-calls, c.ran.Load())
	}
}

func TestPreparePendingSteerDefersBehindAnOpenParkedTurn(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG})
	store := c.withSteer(time.Hour)
	c.park()
	if err := store.Push(c.convID, steer.SourceWorker, "a saved report"); err != nil {
		t.Fatal(err)
	}
	seq, ok, err := c.r.PreparePendingSteer(WithThreadLockHeld(ownerCtx()), c.convID)
	if seq != nil || ok || err != nil {
		t.Fatalf("PreparePendingSteer = %v, %v, %v; want nil, false, nil", seq != nil, ok, err)
	}
	if at := c.steerExpiry("a saved report"); at.Valid {
		t.Fatalf("the deferred report expires at %v, want it held behind the parked turn (D4.5)", at.Time)
	}
	if got := store.Drain(c.convID); len(got) != 1 || got[0].Text != "a saved report" {
		t.Fatalf("queue = %+v, want the report untouched", got)
	}
}
