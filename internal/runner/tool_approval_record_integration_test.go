//go:build db_integration

package runner

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

const recordText = "A scheduled run finished."

// recordOutOfBand appends the record a scheduled run or a delegated worker leaves in the
// conversation, as its recorder does.
func (c *continuation) recordOutOfBand() {
	c.t.Helper()
	if err := c.conv.AppendTurn(ownerCtx(), conversations.AppendTurnParams{
		ConversationID: c.convID, Role: llm.RoleAssistant, Content: recordText,
	}); err != nil {
		c.t.Error(err)
	}
}

// assertRecordAheadOfTheCalls checks the first request of a continuation: valid, with the record
// once, ahead of the parked turn, and each call of ran answered by its own result.
func assertRecordAheadOfTheCalls(t *testing.T, req llm.Request, ran ...string) {
	t.Helper()
	assertRequestValid(t, req)
	if n := strings.Count(requestText(req), recordText); n != 1 {
		t.Fatalf("the request holds the record %d times, want once: %+v", n, req.Messages)
	}
	record := slices.IndexFunc(req.Messages, func(m llm.Message) bool { return m.Content == recordText })
	calls := slices.IndexFunc(req.Messages, func(m llm.Message) bool { return len(m.ToolCalls) > 0 })
	if record < 0 || calls < record {
		t.Fatalf("record at %d, calls at %d; want the record ahead of the calls", record, calls)
	}
	for _, id := range ran {
		if got := lastToolMessage(req, id); !strings.Contains(got, "ran ") {
			t.Fatalf("%s = %q, want its own result", id, got)
		}
	}
}

func (c *continuation) assertRanOnce(tokens map[string]string) {
	c.t.Helper()
	if int(c.ran.Load()) != len(tokens) {
		c.t.Fatalf("ran = %d, want each of the %d accepted calls once", c.ran.Load(), len(tokens))
	}
	for id, token := range tokens {
		if got, n := c.status(token), len(toolAnswers(c.t, c.pool, c.convID, id)); got != string(toolapprovals.StatusDone) || n != 1 {
			c.t.Fatalf("%s = %s with %d tool turns, want done with one", id, got, n)
		}
	}
}

// firstRequest is the next continuation's first model request; a continuation that ran no model
// fails the test.
func (c *continuation) firstRequest(r *Runner) llm.Request {
	c.t.Helper()
	_, reqs := c.next(r)
	if len(reqs) != 1 {
		c.t.Fatalf("the continuation made %d model calls and ran %d tools, want one model call", len(reqs), c.ran.Load())
	}
	return reqs[0]
}

// Measured on the lab VM on 2026-12-23: a reminder wrote its record while two cards waited, both
// were accepted, and neither call ran.
func TestARecordBetweenTheParkAndTheAnswersStillRunsTheCalls(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2},
		agenttest.TextChunks("stop", "done"), agenttest.TextChunks("stop", "still done"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	c.recordOutOfBand()
	c.answer(c.r, tokens["G2"], askuser.ActionAccept)

	assertRecordAheadOfTheCalls(t, c.firstRequest(c.r), "G", "G2")
	c.assertRanOnce(tokens)

	assertRequestValid(t, c.firstRequest(c.r))
	c.assertRanOnce(tokens)
}

// The record lands while the park round's sibling still runs, so the stored order is the calls,
// the record, then the sibling's result.
func TestARecordAheadOfTheSiblingsResultStillRunsTheCall(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callA, callG}, agenttest.TextChunks("stop", "done"))
	read, _ := c.r.registry.Get("read_notes")
	read.(*parkFixtureTool).onRun = c.recordOutOfBand
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	assertRecordAheadOfTheCalls(t, c.firstRequest(c.r), "A", "G")
	c.assertRanOnce(tokens)
}

// A declined card's answer lands behind the record; the accepted call beside it still runs, and
// the model reads the decline, not a crash stand-in.
func TestARecordAheadOfADeclineStillRunsTheAcceptedCall(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2}, agenttest.TextChunks("stop", "done"))
	tokens := c.park()
	c.recordOutOfBand()
	c.answer(c.r, tokens["G2"], askuser.ActionDecline)
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	req := c.firstRequest(c.r)
	assertRecordAheadOfTheCalls(t, req, "G")
	if got := lastToolMessage(req, "G2"); c.ran.Load() != 1 || !strings.Contains(got, "The operator declined skill_manage") {
		t.Fatalf("ran = %d, G2 = %q; want G alone run and the decline read", c.ran.Load(), got)
	}
}

// A record written while an accepted call executes lands among the results the prelude writes; the
// next request still pairs every call with its own result.
func TestARecordWhileTheCallsRunKeepsTheNextRequestValid(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2},
		agenttest.TextChunks("stop", "done"), agenttest.TextChunks("stop", "still done"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	c.answer(c.r, tokens["G2"], askuser.ActionAccept)
	c.during = sync.OnceFunc(c.recordOutOfBand)
	assertRequestValid(t, c.firstRequest(c.r))
	c.assertRanOnce(tokens)
	req := c.firstRequest(c.r)
	assertRequestValid(t, req)
	if n := strings.Count(requestText(req), recordText); n != 1 {
		t.Fatalf("the next request holds the record %d times, want once", n)
	}
	c.assertRanOnce(tokens)
}

func TestARestartBetweenTheRecordAndTheAcceptRunsOnce(t *testing.T) {
	pool := migratedRunnerPool(t)
	c := newContinuation(t, pool, nil, []llm.ToolCall{callG})
	tokens := c.park()
	c.recordOutOfBand()

	c.client = agenttest.NewFakeClient(agenttest.TextChunks("stop", "done"))
	restarted, _, _ := newParkIntegrationRunnerFor(t, pool, c.client, nil)
	c.count(restarted)
	c.answer(restarted, tokens["G"], askuser.ActionAccept)
	assertRecordAheadOfTheCalls(t, c.firstRequest(restarted), "G")
	c.assertRanOnce(tokens)
}

// Two surfaces ask for the continuation at once: one runs the call, the other finds nothing open.
func TestTwoContinuationsPastARecordRunTheCallOnce(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG},
		agenttest.TextChunks("stop", "done"), agenttest.TextChunks("stop", "still done"))
	tokens := c.park()
	c.recordOutOfBand()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	var both sync.WaitGroup
	for range 2 {
		both.Go(func() {
			if _, err := drain(c.r.Turn(ownerCtx(), c.convID, nil)); err != nil {
				t.Errorf("continuation: %v", err)
			}
		})
	}
	both.Wait()
	c.assertRanOnce(tokens)
	for _, req := range c.client.RecordedRequests()[1:] {
		assertRequestValid(t, req)
	}
}

// A crash cut one accepted call and left the other waiting, with a record after them: the cut one
// is answered as unknown and never runs again, the other runs.
func TestARecordAfterACrashedCallStillRunsTheOther(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG, callG2}, agenttest.TextChunks("stop", "done"))
	tokens := c.park()
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	c.answer(c.r, tokens["G2"], askuser.ActionAccept)
	if err := c.store.Transition(ownerCtx(), localIdentityID, c.recordOf("G").ID, toolapprovals.StatusAccepted, toolapprovals.StatusRunning); err != nil {
		t.Fatal(err)
	}
	c.recordOutOfBand()
	assertRecordAheadOfTheCalls(t, c.firstRequest(c.r), "G2")
	if g, g2 := c.status(tokens["G"]), c.status(tokens["G2"]); c.ran.Load() != 1 ||
		g != string(toolapprovals.StatusUnknown) || g2 != string(toolapprovals.StatusDone) {
		t.Fatalf("ran = %d, G = %s, G2 = %s; want G2 alone run and G unknown", c.ran.Load(), g, g2)
	}
}

// scheduledWords is a job that says recordText, and the scheduler's seams over this conversation.
type scheduledWords struct{ c *continuation }

func (scheduledWords) Meta() cron.HandlerMeta { return cron.HandlerMeta{MaxDuration: time.Minute} }

func (scheduledWords) Run(context.Context, cron.Job) (string, error) { return recordText, nil }

func (scheduledWords) CompleteRun(context.Context, cron.CompleteRunParams) error { return nil }

func (w scheduledWords) AppendAssistantTurn(context.Context, string, string, string) error {
	w.c.recordOutOfBand()
	return nil
}

func (w scheduledWords) AppendReportTurn(context.Context, string, string, string, string, string) error {
	w.c.recordOutOfBand()
	return nil
}

// A card can wait for days: a turn that stopped on one holds the conversation no more, so a result is
// written when its job ends, and the call still runs once it is accepted.
func TestAResultDoesNotWaitForACard(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG}, agenttest.TextChunks("stop", "done"))
	tokens := c.park()
	words := scheduledWords{c}
	dispatch := cron.NewDispatch(map[cron.TaskKind]cron.Handler{cron.KindReminder: words},
		cron.DispatchDeps{Store: words, ConversationRecorder: words, Turns: c.r})
	if err := dispatch.Dispatch(ownerCtx(), cron.Task{
		ID: "task-1", Kind: cron.KindReminder, NotifyRoute: string(cron.RouteStdout), IdentityID: localIdentityID, OriginConversationID: c.convID,
	}, &cron.Claim{RunID: "run-1"}); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, c.pool, `SELECT count(*) FROM aura.conversation_turns WHERE conversation_id=$1 AND content='`+recordText+`'`, c.convID); n != 1 {
		t.Fatalf("with the card open the result is there %d times, want once", n)
	}
	c.answer(c.r, tokens["G"], askuser.ActionAccept)
	assertRecordAheadOfTheCalls(t, c.firstRequest(c.r), "G")
	c.assertRanOnce(tokens)
}
