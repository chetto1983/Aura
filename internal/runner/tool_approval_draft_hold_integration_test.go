//go:build db_integration

package runner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/jackc/pgx/v5/pgxpool"
)

// sendCall is a WhatsApp send an older version parked as a draft for review.
var sendCall = agenttest.MakeToolCall("S", "whatsapp__send_message", `{"recipient":"12345","message":"ciao"}`)

// oldDraftTool parks its call as an older version of Aura parked a WhatsApp send: a pending draft that
// waits for no time, behind a review pause. Such a card outlives the upgrade.
type oldDraftTool struct {
	parkFixtureTool
	t    *testing.T
	pool *pgxpool.Pool
}

func (o *oldDraftTool) HostReview(_ context.Context, conversationID, toolCallID string, _ json.RawMessage) (*tools.ErrAwaitingUserInput, bool) {
	id := pgtest.OldImmediateDraft(o.t, o.pool, localIdentityID, conversationID, toolCallID)
	return &tools.ErrAwaitingUserInput{
		Question: "Review this message before sending", Kind: tools.KindApproval, Priority: 90, ToolCallID: toolCallID,
		ResumeContext: json.RawMessage(`{"type":"message_draft","draft_id":"` + id + `"}`),
	}, true
}

func newOldDraftTool(t *testing.T, pool *pgxpool.Pool) tools.Tool {
	return &oldDraftTool{t: t, pool: pool, spec: tools.Spec{
		Name: "whatsapp__send_message", Summary: "send", Description: "send", Parameters: json.RawMessage(`{"type":"object"}`), Mutating: true,
	}}
}

// newDraftContinuation is newContinuation with a send that parks an old draft and the draft store wired.
func newDraftContinuation(t *testing.T, pool *pgxpool.Pool, calls []llm.ToolCall, rounds ...agenttest.FakeTurn) *continuation {
	t.Helper()
	c := newContinuation(t, pool, []tools.Tool{newOldDraftTool(t, pool)}, calls, rounds...)
	c.r.messageDrafts = messagedrafts.NewStore(pool)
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

// The accept's continuation answers the parked turn's own draft that expired before the accept,
// and runs the accepted call in that turn (fw2r m1): with the draft left pending the turn would not
// be ready, and the call would wait for another trigger or lapse as not_run.
func TestAnAcceptWhoseOwnDraftExpiredRunsInItsContinuation(t *testing.T) {
	c := newDraftContinuation(t, migratedRunnerPool(t), []llm.ToolCall{sendCall, callG}, agenttest.TextChunks("stop", "done"))
	tokens := c.park()
	c.expireDrafts()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	_, reqs := c.next(c.r)
	if len(reqs) != 1 || c.ran.Load() != 1 || c.status(tokens["G"]) != string(toolapprovals.StatusDone) ||
		!strings.Contains(requestText(reqs[0]), "message review expired without sending") {
		t.Fatalf("model calls = %d, ran = %d, record = %s; want the draft answered and G run in this turn",
			len(reqs), c.ran.Load(), c.status(tokens["G"]))
	}
}

// A draft whose send ended while its answer never committed (state M1) holds no wake: the wake
// answers it with its outcome, never sending it again, and runs.
func TestASentDraftWhoseAnswerNeverLandedIsAnsweredWithItsOutcome(t *testing.T) {
	c := newDraftContinuation(t, migratedRunnerPool(t), []llm.ToolCall{sendCall}, agenttest.TextChunks("stop", "ok"))
	store := c.withSteer(time.Hour)
	if _, err := drain(c.r.Turn(ownerCtx(), c.convID, new("send it"))); err != nil {
		t.Fatal(err)
	}
	c.exec(`UPDATE aura.message_drafts SET status='sent', effective_args=original_args, effective_fingerprint=original_fingerprint, dispatch_started_at=now(), resolved_at=now() WHERE conversation_id=$1`, c.convID)
	if n := c.wake(store); n != 1 {
		t.Fatalf("the wake made %d model calls behind a sent draft, want one", n)
	}
	if reqs := c.client.RecordedRequests(); !strings.Contains(requestText(reqs[len(reqs)-1]), "message sent") {
		t.Fatal("the model did not read the draft's outcome")
	}
	if pending, err := c.r.pause.ListPending(ownerCtx(), c.convID); err != nil || len(pending) != 0 {
		t.Fatalf("pending after the wake = %v, %v; want the review answered", pending, err)
	}
}

// staleCards answers ListPending with the cards read before another writer answered one of them.
type staleCards struct {
	PauseStore
	cards []askuser.Pending
}

func (s staleCards) ListPending(context.Context, string) ([]askuser.Pending, error) {
	return s.cards, nil
}

// A settled draft whose claim another writer won between the card read and the resolve (state M2)
// is that writer's answer: the wake neither fails nor answers it twice.
func TestADraftClaimLostToAnotherWriterIsNotAnError(t *testing.T) {
	c := newDraftContinuation(t, migratedRunnerPool(t), []llm.ToolCall{sendCall}, agenttest.TextChunks("stop", "ok"))
	if _, err := drain(c.r.Turn(ownerCtx(), c.convID, new("send it"))); err != nil {
		t.Fatal(err)
	}
	c.expireDrafts()
	cards, err := c.r.pause.ListPending(ownerCtx(), c.convID)
	if err != nil || len(cards) != 1 {
		t.Fatalf("cards = %v, %v; want the review", cards, err)
	}
	id, _ := messagedrafts.PauseDraftID(cards[0].ResumeContext)
	if _, err := c.r.ResolveMessageDraft(ownerCtx(), id, "decline", nil); err != nil {
		t.Fatalf("the other writer's answer: %v", err)
	}
	c.r.pause = staleCards{PauseStore: c.r.pause, cards: cards}
	if _, err := c.r.holdBehindParkedTurn(WithThreadLockHeld(ownerCtx()), c.convID); err != nil {
		t.Fatalf("a lost claim failed the wake: %v", err)
	}
	if n := len(toolAnswers(t, c.pool, c.convID, "S")); n != 1 {
		t.Fatalf("answers for S = %d, want the winner's one", n)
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
