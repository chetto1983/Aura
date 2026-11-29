//go:build db_integration

package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/toolinvocations"
	"github.com/jackc/pgx/v5"
)

// recordOf is the open record of call id.
func (c *continuation) recordOf(id string) toolapprovals.Record {
	c.t.Helper()
	records, err := c.store.Open(ownerCtx(), localIdentityID, c.convID)
	if err != nil {
		c.t.Fatal(err)
	}
	for _, rec := range records {
		if rec.ToolCallID == id {
			return rec
		}
	}
	c.t.Fatalf("no open record for %s", id)
	return toolapprovals.Record{}
}

// exec runs one raw fixture statement as the conversation's owner.
func (c *continuation) exec(query string, args ...any) {
	c.t.Helper()
	asOwner(c.t, c.pool, localIdentityID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ownerCtx(), query, args...)
		return err
	})
}

// turnPlace is a turn's seq and the turn it continues.
type turnPlace struct{ seq, parent int }

// latestTurn is the newest turn that where selects (a SQL condition over the turn's columns).
func (c *continuation) latestTurn(where string) turnPlace {
	c.t.Helper()
	var p turnPlace
	asOwner(c.t, c.pool, localIdentityID, func(tx pgx.Tx) error {
		return tx.QueryRow(ownerCtx(), `SELECT seq, coalesce(parent_seq, 0) FROM aura.conversation_turns
			WHERE conversation_id=$1 AND `+where+` ORDER BY seq DESC LIMIT 1`, c.convID).Scan(&p.seq, &p.parent)
	})
	return p
}

// latestSeq is the conversation's newest turn.
func (c *continuation) latestSeq() int {
	c.t.Helper()
	seq, err := c.conv.LatestTurnSeq(ownerCtx(), c.convID)
	if err != nil {
		c.t.Fatal(err)
	}
	return seq
}

// A crash after the Start leaves the record running with no result: the next turn answers the
// call as of unknown outcome, and nothing runs it again.
func TestCrashAfterTheClaimBecomesOutcomeUnknown(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "ok"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	if err := c.store.Transition(ownerCtx(), localIdentityID, c.recordOf("G").ID, toolapprovals.StatusAccepted, toolapprovals.StatusRunning); err != nil {
		t.Fatal(err)
	}
	_, reqs := c.next(c.r)
	assertRequestValid(t, reqs[0])
	if c.ran.Load() != 0 || c.status(tokens["G"]) != string(toolapprovals.StatusUnknown) ||
		lastToolMessage(reqs[0], "G") != unknownText("skill_manage", gatedBrief) {
		t.Fatalf("ran = %d, record = %s, G = %q", c.ran.Load(), c.status(tokens["G"]), lastToolMessage(reqs[0], "G"))
	}
}

// A crash after the result landed and before the record moved: the next turn marks it done.
func TestRunningWithACommittedResultBecomesDone(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "ok"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	if err := c.store.Transition(ownerCtx(), localIdentityID, c.recordOf("G").ID, toolapprovals.StatusAccepted, toolapprovals.StatusRunning); err != nil {
		t.Fatal(err)
	}
	if err := c.conv.AppendTurn(ownerCtx(), conversations.AppendTurnParams{
		ConversationID: c.convID, Role: llm.RoleTool, ToolCallID: "G", Content: "ran skill_manage",
	}); err != nil {
		t.Fatal(err)
	}
	c.next(c.r)
	if c.ran.Load() != 0 || c.status(tokens["G"]) != string(toolapprovals.StatusDone) || len(toolAnswers(t, c.pool, c.convID, "G")) != 1 {
		t.Fatalf("ran = %d, record = %s, tool turns = %d", c.ran.Load(), c.status(tokens["G"]), len(toolAnswers(t, c.pool, c.convID, "G")))
	}
}

// Review Focus 3: a message sent on the head while one card is accepted and one pending closes
// both as not run, answered before the user turn, which continues the last answer.
func TestUserMessageClosesPendingAndAcceptedOnTheUsersBranch(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2}, agenttest.TextChunks("stop", "ok"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	head := c.latestSeq()

	before := len(c.client.RecordedRequests())
	if _, err := drain(c.r.Turn(WithBranchLeaf(ownerCtx(), head), c.convID, new("never mind, keep them"))); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"G", "G2"} {
		if got := c.status(tokens[id]); got != string(toolapprovals.StatusNotRun) {
			t.Fatalf("%s = %s, want not_run", id, got)
		}
	}
	if user := c.latestTurn("role='user'"); user.seq != head+3 || user.parent != head+2 {
		t.Fatalf("user turn %d continues %d, want %d continuing the last answer %d", user.seq, user.parent, head+3, head+2)
	}
	reqs := c.client.RecordedRequests()[before:]
	assertRequestValid(t, reqs[0])
	if c.ran.Load() != 0 || !strings.Contains(lastToolMessage(reqs[0], "G"), "was not run: the conversation moved on") {
		t.Fatalf("ran = %d, G = %q", c.ran.Load(), lastToolMessage(reqs[0], "G"))
	}
}

// I1: the recovery of a crashed call appends its unknown answer before the message's user turn
// lands, and the user turn sent on the head continues it, never branches beside it.
func TestUserMessageAfterACrashContinuesTheUnknownAnswer(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "ok"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	if err := c.store.Transition(ownerCtx(), localIdentityID, c.recordOf("G").ID, toolapprovals.StatusAccepted, toolapprovals.StatusRunning); err != nil {
		t.Fatal(err)
	}
	head := c.latestSeq()
	before := len(c.client.RecordedRequests())
	if _, err := drain(c.r.Turn(WithBranchLeaf(ownerCtx(), head), c.convID, new("what happened?"))); err != nil {
		t.Fatal(err)
	}
	if user := c.latestTurn("role='user'"); c.status(tokens["G"]) != string(toolapprovals.StatusUnknown) ||
		user.seq != head+2 || user.parent != head+1 {
		t.Fatalf("record %s, user turn %d continues %d; want unknown and %d continuing the answer %d",
			c.status(tokens["G"]), user.seq, user.parent, head+2, head+1)
	}
	reqs := c.client.RecordedRequests()[before:]
	assertRequestValid(t, reqs[0])
	if got := lastToolMessage(reqs[0], "G"); c.ran.Load() != 0 || got != unknownText("skill_manage", gatedBrief) {
		t.Fatalf("ran = %d, G = %q", c.ran.Load(), got)
	}
}

func TestContinuationWithAPendingCardRunsNoModel(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2}, agenttest.TextChunks("stop", "ok"))
	c.answer(c.r, c.park()["G"], askuser.ActionAccept)
	evs, reqs := c.next(c.r)
	if len(evs) != 0 || len(reqs) != 0 || c.ran.Load() != 0 {
		t.Fatalf("events = %d, model calls = %d, ran = %d; want none", len(evs), len(reqs), c.ran.Load())
	}
}

// An ask_user card is outside this project: with no record, a turn without a message runs the
// model as it always did.
func TestContinuationWithOnlyAnAskUserCardRunsTheModel(t *testing.T) {
	ask := agenttest.MakeToolCall("Q", "ask_user", `{"question":"Which skills?","kind":"clarification"}`)
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{ask}, agenttest.TextChunks("stop", "ok"))
	if _, err := drain(c.r.Turn(ownerCtx(), c.convID, new("tidy up"))); err != nil {
		t.Fatal(err)
	}
	if _, reqs := c.next(c.r); len(reqs) != 1 {
		t.Fatalf("model calls = %d, want the model run", len(reqs))
	}
}

// A draft card of the same turn holds the accepted call back; once the draft is resolved the
// continuation runs it once.
func TestAcceptedGatedCallWaitsForADraftCardOfTheSameTurn(t *testing.T) {
	pool := migratedRunnerPool(t)
	send := &parkFixtureTool{spec: tools.Spec{
		Name: "whatsapp__send_message", Summary: "send", Description: "send", Parameters: json.RawMessage(`{"type":"object"}`),
		TrustedRecipeSource: "recipe:whatsapp", TrustedRecipeTool: "send_message", Mutating: true, Destructive: true,
	}}
	c := newContinuation(t, pool, []tools.Tool{send}, []llm.ToolCall{
		agenttest.MakeToolCall("S", "whatsapp__send_message", `{"recipient":"12345","message":"ciao"}`), callG,
	}, agenttest.TextChunks("stop", "ok"))
	c.r.messageDrafts = messagedrafts.NewStore(pool)
	t.Cleanup(func() { c.exec(`DELETE FROM aura.message_drafts WHERE conversation_id=$1`, c.convID) })
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	if evs, reqs := c.next(c.r); len(evs) != 0 || len(reqs) != 0 || c.ran.Load() != 0 {
		t.Fatalf("with the draft pending: events = %d, model calls = %d, ran = %d; want none", len(evs), len(reqs), c.ran.Load())
	}
	drafts, err := c.r.ListMessageDrafts(ownerCtx(), c.convID)
	if err != nil || len(drafts) != 1 {
		t.Fatalf("drafts = %+v, %v", drafts, err)
	}
	resolution, err := c.r.ResolveMessageDraft(ownerCtx(), drafts[0].ID, "decline", nil)
	if err != nil || resolution.Directive.Outcome != OutcomeContinue {
		t.Fatalf("draft resolve = %+v, %v; want continue", resolution, err)
	}
	c.next(c.r)
	if c.ran.Load() != 1 || c.status(tokens["G"]) != string(toolapprovals.StatusDone) {
		t.Fatalf("ran = %d, record = %s; want once, done", c.ran.Load(), c.status(tokens["G"]))
	}
}

// A branch whose path does not reach the parked turn runs as it would without it.
// Amended 2026-11-29: an edit is a new message. It closes the parked turn's records as not_run
// before the fork, so their answers land on the parked turn's own chain and never under the fork;
// the fork's run reads none of them, and a later decline or expiry finds nothing open.
func TestEditClosesTheParkedTurnOnItsOwnChain(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2}, agenttest.TextChunks("stop", "ok"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	parkedTail := c.latestSeq()
	locked := WithThreadLockHeld(ownerCtx())
	if err := c.r.CloseParkedTurnForEdit(locked, c.convID, 1); err != nil {
		t.Fatal(err)
	}
	leaf, err := c.conv.ForkBranch(ownerCtx(), c.convID, 1, llm.RoleUser, "something else")
	if err != nil {
		t.Fatal(err)
	}
	before := len(c.client.RecordedRequests())
	if _, err := drain(c.r.TurnBranch(locked, c.convID, leaf)); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"G", "G2"} {
		answer := c.latestTurn("role='tool' AND tool_call_id='" + id + "'")
		if c.status(tokens[id]) != string(toolapprovals.StatusNotRun) || answer.parent != parkedTail+i || answer.seq >= leaf {
			t.Fatalf("%s: record %s, answer %d continues %d; want not_run answered on the parked chain after %d, before the fork %d",
				id, c.status(tokens[id]), answer.seq, answer.parent, parkedTail+i, leaf)
		}
	}
	reqs := c.client.RecordedRequests()[before:]
	assertRequestValid(t, reqs[0])
	if c.ran.Load() != 0 || strings.Contains(requestText(reqs[0]), "was not run") {
		t.Fatalf("ran = %d; the fork's run read the parked chain's answers: %+v", c.ran.Load(), reqs[0].Messages)
	}
	if open, err := c.store.Open(ownerCtx(), localIdentityID, c.convID); err != nil || len(open) != 0 {
		t.Fatalf("open records after the edit = %+v, %v; want none", open, err)
	}
	if _, err := c.r.SubmitAnswer(ownerCtx(), tokens["G2"], ResponseInput{Action: askuser.ActionDecline}); err == nil {
		t.Fatal("a decline after the edit resolved a card the edit dismissed")
	}
	if n, err := c.r.ExpirePendingApprovals(ownerCtx(), time.Now().Add(48*time.Hour), 10); err != nil || n != 0 {
		t.Fatalf("expiry after the edit = %d, %v; want nothing to expire", n, err)
	}
}

// T6-R1: an edit of a turn the conversation does not have is refused before it closes anything,
// so the 404 the edit answers leaves the cards open.
func TestEditOfAnUnknownTurnLeavesTheCardsOpen(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2}, agenttest.TextChunks("stop", "ok"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	err := c.r.CloseParkedTurnForEdit(WithThreadLockHeld(ownerCtx()), c.convID, c.latestSeq()+50)
	if !errors.Is(err, conversations.ErrTurnNotFound) {
		t.Fatalf("close for an unknown turn = %v, want ErrTurnNotFound", err)
	}
	if c.status(tokens["G"]) != string(toolapprovals.StatusAccepted) || c.status(tokens["G2"]) != string(toolapprovals.StatusPending) {
		t.Fatalf("records = %s, %s; want accepted and pending, untouched", c.status(tokens["G"]), c.status(tokens["G2"]))
	}
}

// failedWiden is the record store with a SetScope that never lands.
type failedWiden struct{ ToolApprovalStore }

func (failedWiden) SetScope(context.Context, string, string, string) error {
	return errors.New("the scope write was lost")
}

// I5, floor then widen: the accept stores once, and a widen that fails leaves once while the
// session grant is in effect. The record under-reports and never reports a grant that is not.
func TestAFailedWidenLeavesOnceWhileTheSessionGrantHolds(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG},
		agenttest.ToolCallTurn(callG2), agenttest.TextChunks("stop", "ok"))
	c.r.toolApprovals = failedWiden{c.store}
	token := c.park()["G"]
	session := optionValueAs(t, ownerCtx(), c.r.pause, token, gateway.ScopeSession)
	if _, err := c.r.SubmitAnswer(ownerCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: session}); err != nil {
		t.Fatal(err)
	}
	if got := readRecord(t, c.pool, token).scope; got != string(gateway.ScopeOnce) {
		t.Fatalf("record scope = %q after a failed widen, want once", got)
	}
	c.next(c.r)
	if open, err := c.store.Open(ownerCtx(), localIdentityID, c.convID); c.ran.Load() != 2 || err != nil || len(open) != 0 {
		t.Fatalf("ran = %d, open = %+v, %v; want G and the session-granted G2 run, nothing parked", c.ran.Load(), open, err)
	}
}

// D21: 31 minutes after the turn's last decision an accepted call closes as not run, whether a
// continuation or the expiry sweep finds it first.
func TestAcceptedPastTheWindowIsClosedNotRun(t *testing.T) {
	pool := migratedRunnerPool(t)
	for _, by := range []string{"continuation", "sweep"} {
		t.Run(by, func(t *testing.T) {
			c := newContinuation(t, pool, nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "ok"))
			tokens := c.park()
			c.answer(c.r, tokens["G"], askuser.ActionAccept)
			c.exec(`UPDATE aura.tool_approvals SET decided_at = now() - interval '31 minutes' WHERE pause_token=$1`, tokens["G"])
			if by == "continuation" {
				c.next(c.r)
			} else if n, err := c.r.closeStaleAccepted(ownerCtx(), time.Now()); err != nil || n != 1 {
				t.Fatalf("closeStaleAccepted = %d, %v; want one", n, err)
			}
			answers := toolAnswers(t, pool, c.convID, "G")
			if c.ran.Load() != 0 || c.status(tokens["G"]) != string(toolapprovals.StatusNotRun) ||
				len(answers) != 1 || !strings.Contains(answers[0], "was not run") {
				t.Fatalf("ran = %d, record = %s, answers = %q", c.ran.Load(), c.status(tokens["G"]), answers)
			}
		})
	}
}

// M1: the window counts from the turn's last decision, so a card accepted 31 minutes after the
// first one leaves both to run, in the model's order.
func TestSecondCardAfterTheWindowStillRunsTheFirst(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2}, agenttest.TextChunks("stop", "ok"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	c.exec(`UPDATE aura.tool_approvals SET decided_at = now() - interval '31 minutes' WHERE pause_token=$1`, tokens["G"])
	if n, err := c.r.closeStaleAccepted(ownerCtx(), time.Now()); err != nil || n != 0 {
		t.Fatalf("closeStaleAccepted while G2 is pending = %d, %v; want nothing", n, err)
	}
	c.answer(c.r, tokens["G2"], askuser.ActionAccept)
	var order []string
	c.during = func() { order = append(order, "run") }
	c.next(c.r)
	if c.ran.Load() != 2 || len(order) != 2 {
		t.Fatalf("ran = %d, want G and G2 once each", c.ran.Load())
	}
	var seqs []string
	asOwner(t, c.pool, localIdentityID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ownerCtx(), `SELECT tool_call_id FROM aura.conversation_turns
			WHERE conversation_id=$1 AND role='tool' AND tool_call_id IN ('G','G2') ORDER BY seq`, c.convID)
		if err != nil {
			return err
		}
		seqs, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if strings.Join(seqs, ",") != "G,G2" {
		t.Fatalf("results in order %v, want G then G2", seqs)
	}
}

// Something landed after the parked turn: it is no longer the path's tail, so its call does not
// run and no model runs either.
func TestParkedTurnNoLongerTheTailDoesNotRun(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "ok"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	if err := c.conv.AppendTurn(ownerCtx(), conversations.AppendTurnParams{
		ConversationID: c.convID, Role: llm.RoleAssistant, Content: "A scheduled run finished.",
	}); err != nil {
		t.Fatal(err)
	}
	evs, reqs := c.next(c.r)
	if len(evs) != 0 || len(reqs) != 0 || c.ran.Load() != 0 || c.status(tokens["G"]) != string(toolapprovals.StatusAccepted) {
		t.Fatalf("events = %d, model calls = %d, ran = %d, record = %s", len(evs), len(reqs), c.ran.Load(), c.status(tokens["G"]))
	}
}

// Task 5 review: the record and the call's reservation carry the scope that took effect. With no
// durable grant store an "always" accept is a session grant, and neither reports "always".
func TestAcceptedAlwaysRecordsTheScopeThatTookEffect(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "ok"))
	token := c.park()["G"]
	always := optionValueAs(t, ownerCtx(), c.r.pause, token, gateway.ScopeAlways)
	if _, err := c.r.SubmitAnswer(ownerCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: always}); err != nil {
		t.Fatal(err)
	}
	if got := readRecord(t, c.pool, token).scope; got != string(gateway.ScopeSession) {
		t.Fatalf("record scope = %q, want the session grant that took effect", got)
	}
	c.next(c.r)
	rows, err := toolinvocations.New(c.pool).ListByConversation(ownerCtx(), c.convID)
	if err != nil {
		t.Fatal(err)
	}
	var scopes []any
	for _, row := range rows {
		if row.ToolCallID == "G" && row.Event == toolinvocations.EventStart {
			scopes = append(scopes, row.Meta["approval_scope"])
		}
	}
	if c.ran.Load() != 1 || len(scopes) != 1 || scopes[0] != string(gateway.ScopeSession) {
		t.Fatalf("ran = %d, G's reservation scopes = %v; want one run reserved as session", c.ran.Load(), scopes)
	}
}

// T3-I1: a write held behind the parked call already has its "not run" answer. The continuation
// runs the accepted call and leaves the held one alone: not run, and answered once.
func TestContinuationNeverRunsACallHeldBehindTheParkedOne(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil,
		[]llm.ToolCall{callG, agenttest.MakeToolCall("W", "notes_write", `{"note":"x"}`)}, agenttest.TextChunks("stop", "ok"))
	var wrote int
	held, _ := c.r.registry.Get("notes_write")
	held.(*parkFixtureTool).onRun = func() { wrote++ }
	c.answer(c.r, c.park()["G"], askuser.ActionAccept)
	_, reqs := c.next(c.r)
	assertRequestValid(t, reqs[0])
	answers := toolAnswers(t, c.pool, c.convID, "W")
	if c.ran.Load() != 1 || wrote != 0 || len(answers) != 1 || !strings.HasPrefix(answers[0], "Not run:") {
		t.Fatalf("ran G %d, W %d, W's answers %q; want G once and W's one synthetic answer", c.ran.Load(), wrote, answers)
	}
}
