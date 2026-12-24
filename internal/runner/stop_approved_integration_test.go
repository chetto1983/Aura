//go:build db_integration

// The person's Stop over the approved calls of a conversation, on the real stores:
//
//	go test -tags db_integration -race ./internal/runner -run 'TestStop(Closes|Keeps|Of|Racing|That)' -count=1
package runner

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

const gatedCancelled = "The request was cancelled before skill_manage"

func stopApproved(r *Runner, convID string) error {
	return r.StopApproved(WithThreadLockHeld(ownerCtx()), convID)
}

// anotherProcess is a runner over the same stores with nothing of c's in memory.
func (c *continuation) anotherProcess() *Runner {
	c.t.Helper()
	r, _, _ := newParkIntegrationRunnerFor(c.t, c.pool, agenttest.NewFakeClient(), nil)
	r.toolApprovals = toolapprovals.NewStore(c.pool)
	return r
}

func (c *continuation) wantOneCancelledAnswer(id string) {
	c.t.Helper()
	if got := toolAnswers(c.t, c.pool, c.convID, id); len(got) != 1 || !strings.HasPrefix(got[0], gatedCancelled) {
		c.t.Fatalf("%s's tool turns = %q, want the cancelled one alone", id, got)
	}
}

func TestStopClosesOnlyApprovedCallsThatHaveNotBegun(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{
		callG, callG2,
		agenttest.MakeToolCall("G3", "skill_manage", `{"action":"delete","name":"third"}`),
		agenttest.MakeToolCall("G4", "skill_manage", `{"action":"delete","name":"fourth"}`),
	})
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	c.answer(c.r, tokens["G3"], askuser.ActionAccept)
	c.answer(c.r, tokens["G4"], askuser.ActionDecline)
	if err := c.store.Transition(ownerCtx(), localIdentityID, c.recordOf("G3").ID, toolapprovals.StatusAccepted, toolapprovals.StatusRunning); err != nil {
		t.Fatal(err)
	}
	want := map[string]toolapprovals.Status{
		"G": toolapprovals.StatusCancelled, "G2": toolapprovals.StatusPending,
		"G3": toolapprovals.StatusRunning, "G4": toolapprovals.StatusDeclined,
	}
	for _, press := range []string{"first", "second"} {
		if err := stopApproved(c.r, c.convID); err != nil {
			t.Fatalf("%s stop: %v", press, err)
		}
		for id, status := range want {
			if got := c.status(tokens[id]); got != string(status) {
				t.Fatalf("%s stop: %s = %s, want %s", press, id, got, status)
			}
		}
		c.wantOneCancelledAnswer("G")
		for id, n := range map[string]int{"G2": 0, "G3": 0, "G4": 1} {
			if got := toolAnswers(t, c.pool, c.convID, id); len(got) != n {
				t.Fatalf("%s stop: %s's tool turns = %q, want %d", press, id, got, n)
			}
		}
	}
	if _, err := c.r.pause.GetByToken(ownerCtx(), tokens["G2"]); err != nil {
		t.Fatalf("the unanswered card: %v, want it open", err)
	}
}

// The card nobody answered is decided after the Stop: its call runs, the stopped one does not.
func TestStopKeepsTheOtherCardAnswerable(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2}, agenttest.TextChunks("stop", "done"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	if err := stopApproved(c.r, c.convID); err != nil {
		t.Fatal(err)
	}
	if got := c.answer(c.r, tokens["G2"], askuser.ActionAccept); got.Outcome != OutcomeContinue {
		t.Fatalf("the other card's answer = %+v, want the conversation to go on", got)
	}
	_, reqs := c.next(c.r)
	assertRequestValid(t, reqs[0])
	if c.ran.Load() != 1 || c.status(tokens["G"]) != string(toolapprovals.StatusCancelled) || c.status(tokens["G2"]) != string(toolapprovals.StatusDone) {
		t.Fatalf("ran = %d, G = %s, G2 = %s; want G2 alone run", c.ran.Load(), c.status(tokens["G"]), c.status(tokens["G2"]))
	}
	if got := lastToolMessage(reqs[0], "G"); !strings.HasPrefix(got, gatedCancelled) {
		t.Fatalf("the model read G as %q, want it cancelled", got)
	}
}

func TestStopOfAnApprovalAfterARestart(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG})
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	if err := stopApproved(c.anotherProcess(), c.convID); err != nil {
		t.Fatal(err)
	}
	if got := c.status(tokens["G"]); got != string(toolapprovals.StatusCancelled) {
		t.Fatalf("G = %s, want cancelled", got)
	}
	c.wantOneCancelledAnswer("G")
}

func TestStopOfAnotherIdentitysConversationTouchesNothing(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG})
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	stranger := identityctx.WithIdentityID(context.Background(), "43434343-4343-4343-4343-434343434343")
	if err := c.r.StopApproved(WithThreadLockHeld(stranger), c.convID); !errors.Is(err, conversations.ErrConversationNotFound) {
		t.Fatalf("a stranger's stop = %v, want ErrConversationNotFound", err)
	}
	if got := c.status(tokens["G"]); got != string(toolapprovals.StatusAccepted) || len(toolAnswers(t, c.pool, c.convID, "G")) != 0 {
		t.Fatalf("G = %s, want it still accepted and unanswered", got)
	}
}

// A daemon and a REPL share the database and not the thread lock, so a Stop in one can meet the
// call's Start in the other. The record's own move decides, and the thread keeps one answer.
func TestStopRacingTheStartOfTheCall(t *testing.T) {
	pool := migratedRunnerPool(t)
	accepted := func(t *testing.T) (*continuation, *Runner, string) {
		c := newContinuation(t, pool, nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "done"))
		token := c.park()["G"]
		c.answer(c.r, token, askuser.ActionAccept)
		return c, c.anotherProcess(), token
	}
	stop := func(c *continuation, other *Runner) {
		if err := stopApproved(other, c.convID); err != nil {
			c.t.Errorf("stop: %v", err)
		}
	}
	wantOneTruth := func(c *continuation, token string, ran bool) {
		c.t.Helper()
		status, runs, want := c.status(token), int32(0), toolapprovals.StatusCancelled
		if ran {
			runs, want = 1, toolapprovals.StatusDone
		}
		answers := toolAnswers(c.t, pool, c.convID, "G")
		if c.ran.Load() != runs || status != string(want) || len(answers) != 1 || strings.HasPrefix(answers[0], gatedCancelled) == ran {
			c.t.Fatalf("ran = %d, record = %s, answers = %q; want %d, %s and the one answer that says so", c.ran.Load(), status, answers, runs, want)
		}
	}
	t.Run("just before", func(t *testing.T) {
		c, other, token := accepted(t)
		c.r.toolApprovals = &beforeStart{ToolApprovalStore: c.store, run: func(string) { stop(c, other) }}
		_, _ = drain(c.r.Turn(ownerCtx(), c.convID, nil))
		wantOneTruth(c, token, false)
	})
	t.Run("just after", func(t *testing.T) {
		c, other, token := accepted(t)
		c.during = func() { stop(c, other) }
		c.next(c.r)
		wantOneTruth(c, token, true)
	})
	t.Run("at any time", func(t *testing.T) {
		for range 10 {
			c, other, token := accepted(t)
			var both sync.WaitGroup
			both.Go(func() { _, _ = drain(c.r.Turn(ownerCtx(), c.convID, nil)) })
			both.Go(func() { stop(c, other) })
			both.Wait()
			wantOneTruth(c, token, c.ran.Load() > 0)
		}
	})
}

// failsOnce is the pool committer whose close of one record fails the first time.
type failsOnce struct {
	ResumeCommitter
	id string
}

func (f *failsOnce) CommitParkedOutcome(ctx context.Context, id string, from, to toolapprovals.Status, result toolapprovals.CallResult, turn conversations.AppendTurnParams) error {
	if id == f.id {
		f.id = ""
		return errRead
	}
	return f.ResumeCommitter.CommitParkedOutcome(ctx, id, from, to, result, turn)
}

// Each call closes whole or not at all: the failed one keeps its state and has no answer, and the
// next Stop closes it.
func TestStopThatFailsHalfwayIsReportedAndCanBeRepeated(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2})
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	c.answer(c.r, tokens["G2"], askuser.ActionAccept)
	c.r.resumeCommitter = &failsOnce{ResumeCommitter: c.r.resumeCommitter, id: c.recordOf("G2").ID}
	if err := stopApproved(c.r, c.convID); !errors.Is(err, errRead) {
		t.Fatalf("stop = %v, want the failed close reported", err)
	}
	c.wantOneCancelledAnswer("G")
	if got := c.status(tokens["G2"]); got != string(toolapprovals.StatusAccepted) || len(toolAnswers(t, c.pool, c.convID, "G2")) != 0 {
		t.Fatalf("G2 = %s, want it as it was", got)
	}
	if err := stopApproved(c.r, c.convID); err != nil {
		t.Fatal(err)
	}
	c.wantOneCancelledAnswer("G")
	c.wantOneCancelledAnswer("G2")
}
