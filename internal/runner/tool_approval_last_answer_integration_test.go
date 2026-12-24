//go:build db_integration

package runner

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// openCards is a conversation that waits on every kind of card. Its parked turn holds the approval
// G, the draft S still under review and the draft E, whose review is over. The question Q is an
// earlier turn's, because a round that asks one drops its other calls. The worker's question W is
// a background job's.
type openCards struct {
	*continuation
	tokens map[string]string
	drafts map[string]string
}

func newOpenCards(t *testing.T) *openCards {
	t.Helper()
	c := newDraftContinuation(t, migratedRunnerPool(t), []llm.ToolCall{askCall},
		agenttest.ToolCallTurn(expiredCall, sendCall, callG), agenttest.TextChunks("stop", "done"), agenttest.TextChunks("stop", "too much"))
	if _, err := drain(c.r.Turn(ownerCtx(), c.convID, new("che tempo fa"))); err != nil {
		t.Fatal(err)
	}
	o := &openCards{continuation: c, drafts: map[string]string{}}
	o.tokens = c.park()
	// The worker's call id is its own model's, and can be one of the turn's.
	o.tokens["W"] = insertWorkerPause(t, c.r.pause.(*askuser.Store), c.convID, "G", "job", "fence")
	c.exec(`UPDATE aura.paused_states SET resume_context='{"allowed_decisions":["accept","decline","cancel"]}' WHERE conversation_id=$1 AND token=$2`, c.convID, o.tokens["W"])
	c.exec(`UPDATE aura.message_drafts SET expires_at = now() - interval '1 minute' WHERE conversation_id=$1 AND tool_call_id='E'`, c.convID)
	pending, err := c.r.pause.ListPending(ownerCtx(), c.convID)
	if err != nil || len(pending) != 5 {
		t.Fatalf("cards = %d, %v; want one of each kind", len(pending), err)
	}
	for _, p := range pending {
		if id, ok := messagedrafts.PauseDraftID(p.ResumeContext); ok {
			o.drafts[p.ToolCallID] = id
		} else if p.OwningWorkerID == "" {
			o.tokens[p.ToolCallID] = p.Token
		}
	}
	return o
}

// give answers one card as its surface does and returns the outcome every surface reads.
func (o *openCards) give(card string) ResolveOutcome {
	o.t.Helper()
	if id, draft := o.drafts[card]; draft {
		got, err := o.r.ResolveMessageDraft(ownerCtx(), id, "decline", nil)
		if err != nil {
			o.t.Fatalf("decline %s: %v", card, err)
		}
		return got.Directive.Outcome
	}
	return o.answer(o.r, o.tokens[card], askuser.ActionAccept).Outcome
}

var (
	expiredCall = agenttest.MakeToolCall("E", "whatsapp__send_message", `{"recipient":"12345","message":"tardi"}`)
	askCall     = agenttest.MakeToolCall("Q", "ask_user", `{"question":"Quale città?","kind":"clarification"}`)
)

func orders(cards []string) [][]string {
	if len(cards) < 2 {
		return [][]string{cards}
	}
	var all [][]string
	for i, first := range cards {
		for _, rest := range orders(slices.Delete(slices.Clone(cards), i, i+1)) {
			all = append(all, append([]string{first}, rest...))
		}
	}
	return all
}

// Whatever the order, the last of the parked turn's cards continues it, once, and the approved call
// runs. Nothing else holds it: neither the draft nobody can review any more, nor the earlier turn's
// question, nor the worker's, whose answer continues the worker alone.
func TestTheTurnsLastCardContinuesItInAnyOrder(t *testing.T) {
	for _, order := range orders([]string{"G", "S", "W"}) {
		t.Run(strings.Join(order, " "), func(t *testing.T) {
			o := newOpenCards(t)
			last := "S"
			if slices.Index(order, "G") > slices.Index(order, "S") {
				last = "G"
			}
			for _, card := range order {
				if got := o.give(card); (got == OutcomeContinue) != (card == last) {
					t.Fatalf("%s = %v, want the turn continued by %s alone", card, got, last)
				}
				if card == last {
					o.wantRun()
				}
			}
			if due, err := o.r.ContinuationDue(WithThreadLockHeld(ownerCtx()), o.convID); err != nil || due {
				t.Fatalf("due = %v, %v; want nothing left to run", due, err)
			}
			if got := o.give("Q"); got != OutcomeContinue {
				t.Fatalf("the question = %v, want its own reply", got)
			}
		})
	}
}

// wantRun drives the continuation and requires the approved call run once and one model call.
func (o *openCards) wantRun() {
	o.t.Helper()
	_, reqs := o.next(o.r)
	if len(reqs) != 1 || o.ran.Load() != 1 || o.status(o.tokens["G"]) != string(toolapprovals.StatusDone) {
		o.t.Fatalf("model calls = %d, ran = %d, record = %s; want 1, 1, done", len(reqs), o.ran.Load(), o.status(o.tokens["G"]))
	}
}

// A draft of an earlier turn, still under review or not, is not one of the parked turn's cards.
func TestAnEarlierTurnsDraftDoesNotHoldTheApprovedCall(t *testing.T) {
	for name, expired := range map[string]bool{"under review": false, "expired": true} {
		t.Run(name, func(t *testing.T) {
			c := newDraftContinuation(t, migratedRunnerPool(t), []llm.ToolCall{sendCall},
				agenttest.ToolCallTurn(callG), agenttest.TextChunks("stop", "done"))
			if _, err := drain(c.r.Turn(ownerCtx(), c.convID, new("send it"))); err != nil {
				t.Fatal(err)
			}
			tokens := c.park()
			if expired {
				c.expireDrafts()
			}
			if got := c.answer(c.r, tokens["G"], askuser.ActionAccept); got.Outcome != OutcomeContinue {
				t.Fatalf("outcome = %+v, want continue", got)
			}
			if _, reqs := c.next(c.r); len(reqs) != 1 || c.ran.Load() != 1 {
				t.Fatalf("model calls = %d, ran = %d; want 1, 1", len(reqs), c.ran.Load())
			}
		})
	}
}

// scheduledSend parks its call behind the review of a message that a task sends at its time.
type scheduledSend struct {
	parkFixtureTool
	t    *testing.T
	pool *pgxpool.Pool
}

func (s *scheduledSend) HostReview(_ context.Context, conv, call string, _ json.RawMessage) (*tools.ErrAwaitingUserInput, bool) {
	sendAt := time.Now().Add(time.Hour)
	task, err := cron.New(s.pool).CreateTask(ownerCtx(), cron.CreateTaskParams{
		Kind: cron.KindMessage, Spec: cron.ScheduleSpec{Kind: cron.KindAt, RunAt: sendAt, TZ: "UTC"},
		Payload: []byte(`{}`), NextRunAt: sendAt, NotifyRoute: string(cron.RouteNone), Status: "pending_approval", IdentityID: localIdentityID,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	draft, err := messagedrafts.NewStore(s.pool).Create(ownerCtx(), messagedrafts.DraftInput{
		IdentityID: localIdentityID, ConversationID: conv, ToolCallID: call,
		Target: messagedrafts.Target{Recipe: "recipe:whatsapp", Tool: "send_message"}, RegisteredToolName: "whatsapp__send_message",
		OriginalArgs: json.RawMessage(`{"recipient":"10000000000","message":"ciao"}`),
		ExpiresAt:    sendAt.Add(tools.ScheduledMessageGrace), ScheduledTaskID: task.ID, SendAt: sendAt,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() {
		asOwner(s.t, s.pool, localIdentityID, func(tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), `DELETE FROM aura.message_drafts WHERE id = $1`, draft.ID)
			return err
		})
		if _, err := s.pool.Exec(context.Background(), `DELETE FROM aura.scheduler_tasks WHERE id = $1`, task.ID); err != nil {
			s.t.Errorf("clean up the scheduled message: %v", err)
		}
	})
	return &tools.ErrAwaitingUserInput{
		Question: "Review this scheduled message", Kind: tools.KindApproval, Priority: 90, ToolCallID: call,
		ResumeContext: json.RawMessage(`{"type":"message_draft","draft_id":"` + draft.ID + `","task_id":"` + task.ID + `"}`),
	}, true
}

// newScheduledContinuation parks a scheduled message S beside the approval G.
func newScheduledContinuation(t *testing.T) (*continuation, *fakeMessageTasks) {
	t.Helper()
	pool := migratedRunnerPool(t)
	send := &scheduledSend{spec: parkFixtureSpec("schedule_message", true), t: t, pool: pool}
	c := newContinuation(t, pool, []tools.Tool{send},
		[]llm.ToolCall{agenttest.MakeToolCall("S", "schedule_message", `{}`), callG}, agenttest.TextChunks("stop", "done"))
	tasks := &fakeMessageTasks{}
	c.r.messageDrafts, c.r.messageTasks = messagedrafts.NewStore(pool), tasks
	return c, tasks
}

// The person comes back after the message's time, and approves what is left on the list.
func TestAScheduledMessagePastItsReviewDoesNotHoldTheApprovedCall(t *testing.T) {
	c, tasks := newScheduledContinuation(t)
	tokens := c.park()
	c.exec(`UPDATE aura.message_drafts SET send_at = now() - interval '16 minutes', expires_at = now() - interval '1 minute' WHERE conversation_id=$1`, c.convID)
	if got := c.answer(c.r, tokens["G"], askuser.ActionAccept); got.Outcome != OutcomeContinue {
		t.Fatalf("outcome = %+v, want continue", got)
	}
	_, reqs := c.next(c.r)
	if len(reqs) != 1 || c.ran.Load() != 1 || !strings.Contains(requestText(reqs[0]), "message review expired without sending") {
		t.Fatalf("model calls = %d, ran = %d; want 1, 1 and the expiry told", len(reqs), c.ran.Load())
	}
	if len(tasks.activated) != 0 {
		t.Fatalf("activated = %v, want no message sent", tasks.activated)
	}
}

// The decision is committed before the drafts are read: a store that fails then leaves it given.
func TestADraftThatCannotBeSettledDoesNotFailTheAnswer(t *testing.T) {
	logs := captureLogs(t)
	c := newDraftContinuation(t, migratedRunnerPool(t), []llm.ToolCall{sendCall, callG})
	tokens := c.park()
	c.r.messageDrafts = unreachableDrafts(t)
	if got := c.answer(c.r, tokens["G"], askuser.ActionAccept); got.Outcome != OutcomePending {
		t.Fatalf("outcome = %+v, want pending", got)
	}
	if got := c.status(tokens["G"]); got != string(toolapprovals.StatusAccepted) {
		t.Fatalf("record = %s, want accepted", got)
	}
	if !strings.Contains(logs.String(), errDraftStoreDown.Error()) {
		t.Fatalf("log = %q, want the failure", logs.String())
	}
}

// A question is answered without the lock, so a run can hold it.
func TestAQuestionAnsweredDuringARunLeavesTheDraftsToIt(t *testing.T) {
	o := newOpenCards(t)
	unlock, ok := o.r.TryLockThread(ownerCtx(), o.convID)
	if !ok {
		t.Fatal("the conversation is not free")
	}
	defer unlock()
	if got := o.give("Q"); got != OutcomePending {
		t.Fatalf("outcome = %v, want pending", got)
	}
	if n := len(toolAnswers(t, o.pool, o.convID, "E")); n != 0 {
		t.Fatalf("the expired draft was answered %d times during the run, want none", n)
	}
}
