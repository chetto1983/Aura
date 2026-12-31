//go:build db_integration

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/push"
)

// longWork is a worker's model that does not answer the goals with "lungo" in them until it is
// interrupted, and says "fatto" to the others.
type longWork struct{ begun chan struct{} }

func (w longWork) Stream(ctx context.Context, req llm.Request) (<-chan llm.Chunk, error) {
	if !strings.Contains(requestText(req), "lungo") {
		return agenttest.NewFakeClient(agenttest.TextChunks("stop", "Rossi costa 12 €")).Stream(ctx, req)
	}
	w.begun <- struct{}{}
	<-ctx.Done()
	return nil, ctx.Err()
}

// begins sends the workers of a job off, and returns when its long one is at work and the others are
// done.
func (c *jobChat) begins(title string, goals ...string) {
	c.t.Helper()
	long := longWork{begun: make(chan struct{}, 8)}
	c.loop.Worker.Client = long
	c.sendsOut(title, goals...)
	if _, err := c.loop.ProcessOnce(c.ctx); err != nil {
		c.t.Fatal(err)
	}
	select {
	case <-long.begun:
	case <-time.After(20 * time.Second):
		c.t.Fatal("the long worker did not begin")
	}
	for deadline := time.Now().Add(20 * time.Second); c.working() != 1; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			c.t.Fatalf("%d workers are at work, want the long one", c.working())
		}
	}
}

func (c *jobChat) working() int {
	c.t.Helper()
	return c.count(`SELECT count(*) FROM aura.ingestion_jobs WHERE identity_id = $1 AND status IN ('queued', 'running', 'awaiting_input')`, c.owner)
}

func says(texts ...string) []agenttest.FakeTurn {
	turns := make([]agenttest.FakeTurn, len(texts))
	for i, text := range texts {
		turns[i] = agenttest.TextChunks("stop", text)
	}
	return turns
}

var stops = agenttest.ToolCallTurn(newCall("swarm_control", `{"action":"stop"}`))

// "Fermalo", in the chat: the worker that runs is interrupted, Aura says so in the answer to those
// words, and what had been finished is brought once, after it.
func TestFermaloStopsTheJobAndKeepsWhatWasDone(t *testing.T) {
	c := newJobChat(t)
	deviceOf(t, c.pool, c.owner)
	client := agenttest.NewFakeClient(append([]agenttest.FakeTurn{stops}, says("Fermato.", "Rossi chiede 12 €.")...)...)
	c.boots(client)
	c.begins("Prezzi", "prezzi di Rossi", "un lavoro lungo")
	c.write("fermalo")
	c.loop.Wait()
	if n := c.working(); n != 0 {
		t.Fatalf("%d workers still work", n)
	}
	c.answered()
	c.answered()

	turns := c.reads()
	if len(turns) != 6 || !strings.Contains(turns[2], `"outcome":"stopped"`) || !strings.Contains(turns[2], `"parts_done":1`) {
		t.Fatalf("the chat holds %q", turns)
	}
	wantsTurns(t, "at the end", turns, []string{"fermalo", "", turns[2], "Fermato.", "[Prezzi]", "Rossi chiede 12 €."})
	last := requestText(client.RecordedRequests()[2])
	for _, want := range []string{"Outcome: stopped by the person", "do not announce it", "Rossi costa 12"} {
		if !strings.Contains(last, want) {
			t.Errorf("the answer is made without %q", want)
		}
	}
	reader := scheduledRuns{jobs: c.jobs, runs: cron.New(c.pool), conversations: c.homes, telegram: telegram.New(c.pool)}
	refs := c.notices()
	if len(refs) != 1 {
		t.Fatalf("%d notices, want the answer's", len(refs))
	}
	if got, err := reader.Job(c.ctx, c.owner, refs[0]); err != nil || got.Kind != push.JobFinished {
		t.Errorf("the phone reads %+v, %v", got, err)
	}
}

// Nothing was done: no answer comes after "Fermato", on any wake or after a restart, and the phone is
// told nothing. Aura knows of the stop at the person's next words.
func TestNothingFollowsAStopWithNothingDone(t *testing.T) {
	c := newJobChat(t)
	deviceOf(t, c.pool, c.owner)
	c.boots(agenttest.NewFakeClient(append([]agenttest.FakeTurn{stops}, says("Fermato.")...)...))
	c.begins("Prezzi", "un lavoro lungo")
	c.write("fermalo")
	c.loop.Wait()

	client := agenttest.NewFakeClient(says("Dimmi.")...)
	c.boots(client) // the daemon stopped before it could write the record
	c.work()
	c.answered()
	c.answered()
	if turns := c.reads(); len(turns) != 5 || !slices.Equal(turns[3:], []string{"Fermato.", "[Prezzi]"}) || client.CallCount() != 0 || len(c.notices()) != 0 {
		t.Fatalf("the chat holds %q after %d model calls and %d notices", turns, client.CallCount(), len(c.notices()))
	}
	c.write("Altro lavoro")
	if text := requestText(client.RecordedRequests()[0]); !strings.Contains(text, "Outcome: stopped by the person") {
		t.Errorf("Aura does not know of the stop: %s", text)
	}
}

// What the person changes while the job runs is in the worker's next request, and in no other chat.
func TestACorrectionReachesTheWorkerAtItsNextStep(t *testing.T) {
	c := newJobChat(t)
	corrects := agenttest.ToolCallTurn(newCall("swarm_control", `{"action":"correct","text":"solo sotto i 400 €, \"grazie\" 🙂"}`))
	c.boots(agenttest.NewFakeClient(append([]agenttest.FakeTurn{corrects}, says("Va bene, solo sotto i 400 €.", "Ecco i voli.")...)...))
	c.during = func() { c.write("solo sotto i 400 €") }
	worker := agenttest.NewFakeClient(agenttest.ToolCallTurn(newCall("meanwhile", `{}`)), agenttest.TextChunks("stop", "Parti alle 7 con 380 €"))
	c.loop.Worker.Client = worker
	c.sendsOut("Voli", "voli per Oslo")
	c.work()
	c.answered()

	asked := worker.RecordedRequests()
	corrected := func(m llm.Message) bool {
		return strings.Contains(m.Content, `solo sotto i 400 €, "grazie" 🙂</user_steer>`)
	}
	if len(asked) != 2 || slices.ContainsFunc(asked[0].Messages, corrected) || !slices.ContainsFunc(asked[1].Messages, corrected) {
		t.Fatalf("the worker was asked %d times, the last with %q", len(asked), asked[len(asked)-1].Messages[2:])
	}
	turns := c.reads()
	if len(turns) != 6 || !strings.Contains(turns[2], `"outcome":"corrected"`) {
		t.Fatalf("the chat holds %q", turns)
	}
	wantsTurns(t, "at the end", turns[3:], []string{"Va bene, solo sotto i 400 €.", "[Voli]", "Ecco i voli."})
}

// The same words work on Telegram, and nothing is written there after the stop.
func TestAStopWorksOnTelegram(t *testing.T) {
	c := newJobChat(t)
	account := time.Now().UnixNano()
	c.linksTelegram(account, telegram.ThreadConversationID(account))
	c.boots(agenttest.NewFakeClient(append([]agenttest.FakeTurn{stops}, says("Fermato.")...)...))
	c.thread.mine = c.convID
	c.begins("Prezzi", "un lavoro lungo")
	c.write("fermalo")
	c.loop.Wait()
	c.answered()
	if turns := c.reads(); len(turns) != 5 || !slices.Equal(turns[3:], []string{"Fermato.", "[Prezzi]"}) || c.thread.answers != 0 {
		t.Fatalf("the thread holds %q and was given %d answers", turns, c.thread.answers)
	}
}

// The chat is deleted from the cockpit with a job at work: the job stops with it.
func TestDeletingAChatStopsItsJob(t *testing.T) {
	c := newJobChat(t)
	client := agenttest.NewFakeClient()
	c.boots(client)
	c.begins("Prezzi", "prezzi di Rossi", "un lavoro lungo")
	rec := httptest.NewRecorder()
	c.server.Mux().ServeHTTP(rec, httptest.NewRequestWithContext(c.ctx, http.MethodDelete, "/api/conversations/"+c.convID, nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	c.loop.Wait()
	if n := c.working(); n != 0 || c.wake() != 0 || client.CallCount() != 0 {
		t.Fatalf("%d workers still work for a deleted chat, %d model calls", n, client.CallCount())
	}
}
