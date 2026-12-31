//go:build db_integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/swarm"
)

const change = `solo sotto i 400 €, "grazie" 🙂`

var errNoPage = errors.New("no such page")

func corrects(text string) agenttest.FakeTurn {
	args, _ := json.Marshal(map[string]string{"action": "correct", "text": text})
	return agenttest.ToolCallTurn(newCall("swarm_control", string(args)))
}

// correctedOnce is a chat whose model corrects the job at the person's next words, then says each of
// answers.
func correctedOnce(answers ...string) llm.Client {
	return agenttest.NewFakeClient(append([]agenttest.FakeTurn{corrects(change)}, says(append([]string{"Va bene."}, answers...)...)...)...)
}

// requestHolds is whether a request holds the change as the person's own words.
func requestHolds(req llm.Request, text string) bool {
	return slices.ContainsFunc(req.Messages, func(m llm.Message) bool {
		return strings.Contains(m.Content, `<user_steer nonce="`) && strings.Contains(m.Content, ">"+text+"</user_steer>")
	})
}

// told is the last thing swarm_control answered in the chat.
func (c *jobChat) told() string {
	c.t.Helper()
	turns := c.reads()
	for _, turn := range slices.Backward(turns) {
		if strings.Contains(turn, `"outcome":`) {
			return turn
		}
	}
	c.t.Fatalf("swarm_control answered nothing: %q", turns)
	return ""
}

func (c *jobChat) toldOf(wants ...string) {
	c.t.Helper()
	told := c.told()
	for _, want := range wants {
		if !strings.Contains(told, want) {
			c.t.Errorf("Aura is told %s\nwithout %q", told, want)
		}
	}
}

func TestACorrectionBeforeTheWorkerStartsIsInItsFirstRequest(t *testing.T) {
	c := newJobChat(t)
	c.boots(correctedOnce("Ecco i voli."))
	worker := agenttest.NewFakeClient(says("Parti alle 7 con 380 €")...)
	c.loop.Worker.Client = worker
	c.sendsOut("Voli", "voli per Oslo")
	c.write("solo sotto i 400 €")
	c.toldOf(`"outcome":"corrected"`)
	c.work()
	if worker.CallCount() != 1 || !requestHolds(worker.RecordedRequests()[0], change) {
		t.Fatalf("the worker began without the change: %s", requestText(worker.LastRequest()))
	}
	c.answered()
	if turns := c.reads(); turns[len(turns)-1] != "Ecco i voli." || strings.Contains(requestText(worker.LastRequest()), "too late") {
		t.Errorf("the chat holds %q", turns)
	}
}

func TestACorrectionBetweenTwoAttemptsIsInTheNext(t *testing.T) {
	c := newJobChat(t)
	c.boots(correctedOnce())
	failing := true
	var last llm.Request
	c.loop.Worker.Client = saysFor(func(req llm.Request) agenttest.FakeTurn {
		if last = req; failing {
			return agenttest.TextThenErr(errNoPage)
		}
		return agenttest.TextChunks("stop", "Parti alle 7 con 380 €")
	})
	c.sendsOut("Voli", "voli per Oslo")
	if _, err := c.loop.ProcessOnce(c.ctx); err != nil {
		t.Fatal(err)
	}
	c.loop.Wait()
	if n := c.count(`SELECT count(*) FROM aura.ingestion_jobs WHERE identity_id = $1 AND status = 'queued' AND attempt_count = 1`, c.owner); n != 1 {
		t.Fatal("the worker is not between two attempts")
	}
	c.write("solo sotto i 400 €")
	c.toldOf(`"outcome":"corrected"`)
	failing = false
	time.Sleep(5 * time.Millisecond)
	c.work()
	if c.working() != 0 || !requestHolds(last, change) {
		t.Fatalf("the next attempt began without the change: %s", requestText(last))
	}
}

// The worker waits on its card: the change is kept, Aura says that the question is still open, and the
// worker reads the answer and then the change.
func TestACorrectionWhileTheWorkerWaitsForAnAnswer(t *testing.T) {
	c := newJobChat(t)
	var last llm.Request
	c.workers = saysFor(func(req llm.Request) agenttest.FakeTurn {
		if last = req; strings.Contains(requestText(req), "il nuovo") {
			return agenttest.TextChunks("stop", "Col listino nuovo costa 12 €")
		}
		return agenttest.ToolCallTurn(newCall("ask_user", `{"question":"Quale listino?","kind":"clarification"}`))
	})
	c.boots(agenttest.NewFakeClient(says("Costa 12 €.")...))
	c.sendsOut("Prezzi", "prezzi")
	c.work()
	pending, err := c.run.PendingFor(c.ctx, c.convID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("cards %+v, %v", pending, err)
	}
	ctx, err := idempotency.WithWake(c.ctx, c.owner, c.convID, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.server.CorrectJob(ctx, c.owner, c.convID, "", change)
	if raw, _ := json.Marshal(got); err != nil || !strings.Contains(string(raw), `"outcome":"corrected"`) || !strings.Contains(string(raw), `"parts_waiting":1`) {
		t.Fatalf("correct = %s, %v", raw, err)
	}
	if _, err := c.run.SubmitAnswer(c.ctx, pending[0].Token, runner.ResponseInput{Action: askuser.ActionAccept, Content: "il nuovo"}); err != nil {
		t.Fatal(err)
	}
	if n, err := swarm.NewDelegationResumeObserver(c.jobs).ProcessOnce(c.ctx, c.owner, 10); err != nil || n != 1 {
		t.Fatalf("%d workers go on, %v", n, err)
	}
	c.work()
	answer := slices.IndexFunc(last.Messages, func(m llm.Message) bool {
		return m.Role == llm.RoleTool && strings.Contains(m.Content, "il nuovo")
	})
	if answer < 0 || !requestHolds(llm.Request{Messages: last.Messages[answer+1:]}, change) {
		t.Fatalf("the worker went on without the change after its answer: %s", requestText(last))
	}
}

// Aura stops between the change and the worker's next step: the next one's worker has it.
func TestACorrectionSurvivesARestart(t *testing.T) {
	c := newJobChat(t)
	c.boots(correctedOnce("Ecco i voli."))
	living := c.ctx
	ctx, dies := context.WithCancel(c.ctx)
	c.ctx = ctx
	c.begins("Voli", "un viaggio lungo")
	c.ctx = living
	c.write("solo sotto i 400 €")
	c.toldOf(`"outcome":"corrected"`)
	dies()
	c.loop.Wait()
	if c.working() != 1 {
		t.Fatal("the job did not outlive its daemon")
	}
	c.exec(`UPDATE aura.ingestion_jobs SET status = 'running', locked_by = 'gone', locked_until = now() - interval '1 second', next_attempt_at = now() WHERE identity_id = $1`, c.owner)

	c.boots(agenttest.NewFakeClient(says("Ecco i voli.")...))
	worker := agenttest.NewFakeClient(says("Parti alle 7 con 380 €")...)
	c.loop.Worker.Client = worker
	c.work()
	if worker.CallCount() != 1 || !requestHolds(worker.RecordedRequests()[0], change) {
		t.Fatalf("after the restart the worker began without the change (%d calls)", worker.CallCount())
	}
}

// The change comes while the worker writes its last answer: nobody read it, and the answer of the job
// says so and offers to do the work again.
func TestACorrectionThatCameTooLateIsSaid(t *testing.T) {
	c := newJobChat(t)
	chat := agenttest.NewFakeClient(append([]agenttest.FakeTurn{corrects(change)}, says("Va bene.", "Ecco, ma senza la modifica.")...)...)
	c.boots(chat)
	worker := agenttest.NewFakeClient(says("Parti alle 7 con 520 €")...)
	c.loop.Worker.Client = saysFor(func(req llm.Request) agenttest.FakeTurn {
		c.write("solo sotto i 400 €")
		stream, err := worker.Stream(c.ctx, req)
		if err != nil {
			t.Error(err)
		}
		for range stream { //nolint:revive // recorded, its answer is given below.
		}
		return agenttest.TextChunks("stop", "Parti alle 7 con 520 €")
	})
	c.sendsOut("Voli", "voli per Oslo")
	c.work()
	c.toldOf(`"outcome":"corrected"`)
	c.answered()
	if n := worker.CallCount(); n != 1 || requestHolds(worker.LastRequest(), change) {
		t.Fatalf("the worker was asked %d times, or read the change: this is not the late case", n)
	}
	last := chat.LastRequest()
	record := last.Messages[slices.IndexFunc(last.Messages, func(m llm.Message) bool { return strings.HasPrefix(m.Content, `[Background job "Voli"]`) })].Content
	if !strings.Contains(record, "finished before this change reached it: ") || !strings.Contains(record, "solo sotto i 400 €") {
		t.Errorf("the record does not say that the change came too late: %s", record)
	}
	if text := requestText(last); !strings.Contains(text, "offer to do that part again with the change") {
		t.Errorf("Aura is not asked to say it: %s", text)
	}
}

// The chat's queue has no room for the worker's copy: the change is taken all the same, and the answer
// says that the work was done without it.
func TestACorrectionIsNotLostToAFullQueue(t *testing.T) {
	c := newJobChat(t)
	chat := agenttest.NewFakeClient(says("Dimmi.", "Ecco, ma senza la modifica.")...) // the eight messages have their own answer first
	c.boots(chat)
	c.loop.Worker.Client = saysFor(func(llm.Request) agenttest.FakeTurn {
		for range 8 {
			if err := c.queue.Push(c.convID, "cockpit", "altro"); err != nil {
				t.Error(err)
			}
		}
		ctx, err := idempotency.WithWake(c.ctx, c.owner, c.convID, "test", "")
		if err != nil {
			t.Error(err)
		}
		if got, err := c.server.CorrectJob(ctx, c.owner, c.convID, "", change); err != nil || got.Outcome != "corrected" {
			t.Errorf("correct = %+v, %v", got, err)
		}
		return agenttest.TextChunks("stop", "Parti alle 7 con 520 €")
	})
	c.sendsOut("Voli", "voli per Oslo")
	c.work()
	c.answered()
	if text := requestText(chat.LastRequest()); !strings.Contains(text, "finished before this change reached it: solo sotto i 400 €") {
		t.Errorf("the change is lost: %s", text)
	}
}

// One part had finished: the change cannot be in it, and Aura knows which part it is.
func TestACorrectionNamesThePartsAlreadyDone(t *testing.T) {
	c := newJobChat(t)
	c.boots(correctedOnce())
	c.begins("Viaggio", "prezzi di Rossi", "un viaggio lungo")
	c.write("solo sotto i 400 €")
	c.toldOf(`"outcome":"corrected"`, `"parts_without_change":["prezzi di Rossi"]`, "offer to do them again")
	c.runs.Close()
	c.loop.Wait()
}

func TestTheNinthCorrectionIsRefused(t *testing.T) {
	c := newJobChat(t)
	var turns []agenttest.FakeTurn
	for i := range 9 {
		turns = append(turns, corrects("modifica "+strconv.Itoa(i+1)))
		turns = append(turns, says("Va bene.")...)
	}
	c.boots(agenttest.NewFakeClient(turns...))
	c.sendsOut("Voli", "voli per Oslo")
	for i := range 9 {
		c.write("cambia")
		want := `"outcome":"corrected"`
		if i == 8 {
			want = `"outcome":"too_many_changes"`
		}
		c.toldOf(want)
	}
	worker := agenttest.NewFakeClient(says("fatto")...)
	c.loop.Worker.Client = worker
	c.work()
	req := worker.LastRequest()
	if !requestHolds(req, "modifica 8") || requestHolds(req, "modifica 9") || strings.Index(requestText(req), "modifica 1<") > strings.Index(requestText(req), "modifica 8<") {
		t.Errorf("the worker reads %s", requestText(req))
	}
}

func TestACorrectionWithANULReachesTheWorker(t *testing.T) {
	c := newJobChat(t)
	c.boots(agenttest.NewFakeClient(append([]agenttest.FakeTurn{corrects("«è» \x00 fine 🙂")}, says("Va bene.")...)...))
	c.sendsOut("Voli", "voli per Oslo")
	c.write("cambia")
	c.toldOf(`"outcome":"corrected"`)
	worker := agenttest.NewFakeClient(says("fatto")...)
	c.loop.Worker.Client = worker
	c.work()
	if text := requestText(worker.LastRequest()); !strings.Contains(text, "«è» [NUL] fine 🙂") {
		t.Errorf("the worker reads %s", text)
	}
}

// The person corrects from two devices at once: both changes are kept, once each.
func TestTwoCorrectionsAtOnceAreBothKept(t *testing.T) {
	c := newJobChat(t)
	c.boots(agenttest.NewFakeClient())
	c.sendsOut("Voli", "voli per Oslo", "treni per Oslo")
	var both sync.WaitGroup
	for _, text := range []string{"solo diretti", "solo di mattina"} {
		ctx, err := idempotency.WithWake(c.ctx, c.owner, c.convID, uuid.NewString(), "")
		if err != nil {
			t.Fatal(err)
		}
		both.Go(func() {
			for range 2 { // and each call is repeated, as after a lost answer
				if got, err := c.server.CorrectJob(ctx, c.owner, c.convID, "", text); err != nil || got.Outcome != "corrected" {
					t.Errorf("%s: %+v, %v", text, got, err)
				}
			}
		})
	}
	both.Wait()
	var mu sync.Mutex
	var asked []string
	c.loop.Worker.Client = saysFor(func(req llm.Request) agenttest.FakeTurn {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, requestText(req))
		return agenttest.TextChunks("stop", "fatto")
	})
	c.work()
	if len(asked) != 2 {
		t.Fatalf("%d workers ran", len(asked))
	}
	for _, text := range asked {
		if strings.Count(text, "solo diretti") != 1 || strings.Count(text, "solo di mattina") != 1 {
			t.Errorf("a worker reads %s", text)
		}
	}
}

func TestAStopRightAfterACorrectionAndTheOtherWayRound(t *testing.T) {
	c := newJobChat(t)
	job := newCall("swarm_control", `{"action":"correct","text":"x"}`)
	c.boots(agenttest.NewFakeClient(
		corrects(change), agenttest.TextChunks("stop", "Va bene."), stops, agenttest.TextChunks("stop", "Fermato."),
		agenttest.ToolCallTurn(job), agenttest.TextChunks("stop", "Non c'è niente in corso."),
	))
	c.begins("Voli", "un viaggio lungo")
	c.write("solo sotto i 400 €")
	c.write("fermalo")
	c.toldOf(`"outcome":"stopped"`)
	c.loop.Wait()
	c.write("solo diretti")
	c.toldOf(`"outcome":"none_running"`)
	c.work()
	c.answered()
	if turns := c.reads(); c.working() != 0 || turns[len(turns)-1] != "[Voli]" {
		t.Errorf("the chat holds %q", turns)
	}
}

func TestACorrectionWorksOnTelegram(t *testing.T) {
	c := newJobChat(t)
	account := time.Now().UnixNano()
	c.linksTelegram(account, telegram.ThreadConversationID(account))
	c.boots(correctedOnce("Ecco i voli."))
	c.thread.mine = c.convID
	c.sendsOut("Voli", "voli per Oslo")
	c.write("solo sotto i 400 €")
	worker := agenttest.NewFakeClient(says("Parti alle 7 con 380 €")...)
	c.loop.Worker.Client = worker
	c.work()
	c.answered()
	if !requestHolds(worker.LastRequest(), change) || c.thread.answers != 1 {
		t.Errorf("the worker reads %s, and the thread was given %d answers", requestText(worker.LastRequest()), c.thread.answers)
	}
}
