//go:build db_integration

package main

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/steer"
)

// workersSay has each worker answer its own goal.
func workersSay(answers map[string]string) saysFor {
	return func(req llm.Request) agenttest.FakeTurn {
		for goal, answer := range answers {
			if strings.Contains(requestText(req), goal) {
				return agenttest.TextChunks("stop", answer)
			}
		}
		return agenttest.TextThenErr(errors.New("no such goal"))
	}
}

func wantsTurns(t *testing.T, when string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s the chat holds\n%q, want\n%q", when, got, want)
	}
}

// Two jobs end while Aura answers something else: that answer is of what was asked, and then each job
// has its own, the first to end first, with its own result under it.
func TestTwoJobsTwoAnswers(t *testing.T) {
	c := newJobChat(t)
	c.workers = workersSay(map[string]string{"prezzi di Rossi": "Rossi costa 12 €", "voli per Oslo": "Il volo parte alle 7"})
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(newCall("meanwhile", `{}`)), agenttest.TextChunks("stop", "Ecco l'offerta."),
		agenttest.TextChunks("stop", "Rossi chiede 12 €."), agenttest.TextChunks("stop", "Parti alle 7."),
	)
	c.during = func() {
		c.sendsOut("Prezzi", "prezzi di Rossi")
		c.work()
		c.sendsOut("Voli", "voli per Oslo")
		c.work()
		if n, err := c.delivery.WakeEndedJobs(c.ctx, c.owner, 10); n != 2 || err != nil {
			t.Errorf("during the answer %d jobs wait, %v; want two", n, err)
		}
	}
	c.boots(client)
	c.write("Come va l'offerta?")
	before := c.reads()
	c.answered()

	wantsTurns(t, "at the end of the answer", before, []string{"Come va l'offerta?", "", before[2], "Ecco l'offerta."})
	wantsTurns(t, "at the end", c.reads(), append(before, "[Prezzi]", "Rossi chiede 12 €.", "[Voli]", "Parti alle 7."))
	asked := client.RecordedRequests()
	if len(asked) != 4 {
		t.Fatalf("%d model calls, want four", len(asked))
	}
	for i, holds := range []struct{ rossi, oslo bool }{{false, false}, {false, false}, {true, false}, {true, true}} {
		if text := requestText(asked[i]); strings.Contains(text, "Rossi costa 12 €") != holds.rossi || strings.Contains(text, "parte alle 7") != holds.oslo {
			t.Errorf("model call %d reads the wrong results: %s", i+1, text)
		}
	}
}

// settlesNever is an inbox whose answered jobs are never taken off: the daemon died before it could.
type settlesNever struct{ runner.JobInbox }

func (settlesNever) Settle(context.Context, string, string, string, bool) error {
	return errors.New("the daemon is gone")
}

// Wherever the daemon stops, the next one gives the answer that is missing, and none that is not.
func TestResultSurvivesARestart(t *testing.T) {
	ended := func(t *testing.T) *jobChat {
		c := newJobChat(t)
		c.workers = workersSay(map[string]string{"prezzi": "Rossi costa 12 €"})
		c.boots(nil)
		c.sendsOut("Prezzi", "prezzi")
		c.work()
		return c
	}
	want := []string{"[Prezzi]", "Rossi chiede 12 €."}
	answer := func() llm.Client {
		return agenttest.NewFakeClient(agenttest.TextChunks("stop", "Rossi chiede 12 €."))
	}

	t.Run("after the worker ended", func(t *testing.T) {
		c := ended(t)
		c.boots(answer())
		c.answered()
		wantsTurns(t, "after the restart", c.reads(), want)
	})
	t.Run("after the result was written", func(t *testing.T) {
		c := ended(t)
		jobs, err := c.queue.EndedJobs(c.ctx, c.owner, 10)
		if err != nil || len(jobs) != 1 {
			t.Fatalf("ended jobs %v, %v", jobs, err)
		}
		inbox := jobInboxOrNil(c.pool, c.queue, c.homes.store, tidyLocale{lang: locale.LangIT})
		job, owed, err := inbox.Job(c.ctx, c.owner, c.convID, jobs[0].FanoutKey)
		if err != nil || !owed {
			t.Fatalf("owed %v, %v", owed, err)
		}
		if err := c.homes.store.AppendTurn(c.ctx, conversations.AppendTurnParams{
			ConversationID: c.convID, Role: llm.RoleAssistant, Content: job.Record, DeliveryKey: jobs[0].FanoutKey,
		}); err != nil {
			t.Fatal(err)
		}
		c.boots(answer())
		c.answered()
		wantsTurns(t, "after the restart", c.reads(), want)
	})
	t.Run("after the answer was written", func(t *testing.T) {
		c := ended(t)
		c.inbox = func(inbox runner.JobInbox) runner.JobInbox { return settlesNever{inbox} }
		c.boots(answer())
		if c.wake() != 1 {
			t.Fatal("no job was woken")
		}
		wantsTurns(t, "before the restart", c.reads(), want)
		c.inbox = nil
		again := agenttest.NewFakeClient(agenttest.TextChunks("stop", "Di nuovo."))
		c.boots(again)
		c.answered()
		wantsTurns(t, "after the restart", c.reads(), want)
		if again.CallCount() != 0 {
			t.Error("an answered job was answered again")
		}
	})
}

// The result reaches the person in the workers' own words when the model gives no answer, with the
// question whether to try again what did not work. It is said once, and Aura knows of it afterwards.
func TestResultWhenTheModelFails(t *testing.T) {
	c := newJobChat(t)
	c.workers = workersSay(map[string]string{"prezzi di Rossi": "Rossi costa 12 €"})
	c.boots(saysFor(func(llm.Request) agenttest.FakeTurn { return agenttest.TextThenErr(errors.New("overloaded")) }))
	c.sendsOut("Prezzi", "prezzi di Rossi", "prezzi di Bianchi")
	c.work()
	c.answered()

	turns := c.reads()
	if len(turns) != 2 || turns[0] != "[Prezzi]" {
		t.Fatalf("the chat holds %q, want the result and one message", turns)
	}
	if got, want := agent.PlainRecord(turns[1]), "Rossi costa 12 €\n\nUna parte non è riuscita: «prezzi di Bianchi». Vuoi che la riprovi?"; got != want {
		t.Errorf("the person reads %q, want %q", got, want)
	}

	client := agenttest.NewFakeClient(agenttest.TextChunks("stop", "Lo rimando fuori."))
	c.boots(client)
	c.answered()
	c.write("sì")
	wantsTurns(t, "after the person's yes", c.reads(), append(turns, "sì", "Lo rimando fuori."))
	if text := requestText(client.LastRequest()); strings.Count(text, `[Background job \"Prezzi\"]`) != 1 || !strings.Contains(text, "Vuoi che la riprovi?") {
		t.Errorf("the next answer reads %s", text)
	}
}

// Of a job that did not work Aura is asked to say so and to ask whether to try again, never to do it.
func TestAFailedJobIsToldAndNotRedone(t *testing.T) {
	c := newJobChat(t)
	c.workers = workersSay(nil)
	client := agenttest.NewFakeClient(agenttest.TextChunks("stop", "Non ha funzionato. Riprovo?"))
	c.boots(client)
	c.sendsOut("Prezzi", "prezzi di Bianchi")
	c.work()
	c.answered()
	wantsTurns(t, "at the end", c.reads(), []string{"[Prezzi]", "Non ha funzionato. Riprovo?"})
	if text := requestText(client.LastRequest()); !strings.Contains(text, "ask whether to try again") || !strings.Contains(text, "Do not do the work yourself") {
		t.Errorf("the model is asked %s", text)
	}
	if n := c.count(`SELECT count(*) FROM aura.conversation_turns WHERE conversation_id = $1 AND content LIKE '%whether to try again%'`, c.convID); n != 0 {
		t.Error("what the wake asks of the model was stored in the chat")
	}
}

// A chat on Telegram has the answer there and nowhere else, once, and nothing is queued to be sent
// beside it: not to the channel, not to the phone. A thread cleared meanwhile comes back for it.
func TestTelegramJobAnswersOnTelegram(t *testing.T) {
	c := newJobChat(t)
	c.workers = workersSay(map[string]string{"prezzi": "Rossi costa 12 €"})
	account := time.Now().UnixNano()
	c.linksTelegram(account, telegram.ThreadConversationID(account))
	deviceOf(t, c.pool, c.owner)
	c.boots(agenttest.NewFakeClient(agenttest.TextChunks("stop", "Rossi chiede 12 €.")))
	c.thread.mine = c.convID
	c.sendsOut("Prezzi", "prezzi")
	c.work()
	if _, err := c.run.DeleteConversationLifecycle(c.ctx, c.owner, c.convID); err != nil {
		t.Fatal(err)
	}
	c.answered()

	wantsTurns(t, "at the end", c.reads(), []string{"[Prezzi]", "Rossi chiede 12 €."})
	if c.thread.answers != 1 {
		t.Errorf("Telegram was given %d answers, want one", c.thread.answers)
	}
	if n := c.count(`SELECT count(*) FROM aura.pending_notifications WHERE identity_id = $1`, c.owner); n != 0 {
		t.Errorf("%d notices wait beside the answer", n)
	}
	reader := scheduledRuns{jobs: c.jobs, conversations: c.homes, telegram: telegram.New(c.pool)}
	for _, ref := range c.notices() {
		if notice, err := reader.Job(c.ctx, c.owner, ref); err != nil || notice.ConversationID != "" {
			t.Errorf("the phone is told %+v, %v, of an answer Telegram showed", notice, err)
		}
	}
}

// A question of Aura's is open in the chat for three days and more: the result waits behind it, however
// old, and comes once the person has answered and Aura has gone on from it.
func TestResultOutlivesAWaitingCard(t *testing.T) {
	c := newJobChat(t)
	c.workers = workersSay(map[string]string{"prezzi": "Rossi costa 12 €"})
	c.boots(agenttest.NewFakeClient(
		agenttest.ToolCallTurn(newCall("ask_user", `{"question":"Quale listino?","kind":"clarification"}`)),
		agenttest.TextChunks("stop", "Uso il listino nuovo."), agenttest.TextChunks("stop", "Rossi chiede 12 €."),
	))
	c.sendsOut("Prezzi", "prezzi")
	c.write("Prepara l'offerta")
	c.work()
	for _, table := range []string{"steer_queue", "paused_states", "conversation_turns"} {
		c.exec(`UPDATE aura.` + table + ` SET created_at = created_at - interval '3 days' WHERE conversation_id::text = '` + c.convID + `'`)
	}
	asked := c.reads()
	waits := func(when string) {
		t.Helper()
		if _, err := steer.NewSweeper(c.pool, c.homes.store).ExpireDue(c.ctx, time.Now().Add(24*time.Hour), 100); err != nil {
			t.Fatal(err)
		}
		if n := c.wake(); n != 1 {
			t.Errorf("%s %d jobs are owed, want the one", when, n)
		}
	}
	waits("under the card")
	wantsTurns(t, "under the card", c.reads(), asked)

	pending, err := c.run.PendingFor(c.ctx, c.convID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending %v, %v", pending, err)
	}
	if directive, err := c.run.SubmitAnswer(c.ctx, pending[0].Token, runner.ResponseInput{Action: askuser.ActionAccept, Content: "il nuovo"}); err != nil || directive.Outcome != runner.OutcomeContinue {
		t.Fatalf("directive %+v, %v", directive, err)
	}
	waits("between the answer and what follows it")
	if _, err := drainForPause(c.run.Turn(c.ctx, c.convID, nil)); err != nil {
		t.Fatal(err)
	}
	c.answered()
	got := c.reads()
	if tail := got[len(got)-3:]; !slices.Equal(tail, []string{"Uso il listino nuovo.", "[Prezzi]", "Rossi chiede 12 €."}) {
		t.Errorf("the chat ends with %q", tail)
	}
}

var listedFile = regexp.MustCompile(`- (\S+) \(asset_id: ([0-9a-f-]{36})\)`)

// The files the workers stored are named in the result with what send_file takes, never with a path.
// Each is handed over by the answer: its card is there as it streams and after a reload, on the call
// that delivered it, and the library keeps one row of it. Another person's file is refused.
func TestJobFilesReachTheAnswer(t *testing.T) {
	c := newJobChat(t)
	made := agenttest.ToolCallTurn(newCall("makes_file", `{"name":"confronto.xlsx"}`), newCall("makes_file", `{"name":"grafico.png"}`))
	c.workers = agenttest.NewFakeClient(made, agenttest.TextChunks("stop", "Ecco i due file"))
	stranger := newJobChat(t)
	foreign, err := stranger.files.svc.IngestAgentFile(stranger.ctx, assets.AgentIngestRequest{
		IdentityID: stranger.owner, ThreadID: c.convID, FileName: "segreto.pdf", SizeBytes: 1, Reader: strings.NewReader("x"),
	})
	if err != nil {
		t.Fatal(err)
	}
	var record string
	c.boots(saysFor(func(req llm.Request) agenttest.FakeTurn {
		if record != "" {
			return agenttest.TextChunks("stop", "Ecco il confronto e il grafico.")
		}
		record = requestText(req)
		calls := []llm.ToolCall{newCall("send_file", `{"asset_id":"`+foreign.ID+`"}`)}
		for _, file := range listedFile.FindAllStringSubmatch(record, -1) {
			calls = append(calls, newCall("send_file", `{"asset_id":"`+file[2]+`"}`))
		}
		return agenttest.ToolCallTurn(calls...)
	}))
	c.sendsOut("Confronto", "confronta i prezzi")
	c.work()

	unlock, free := c.run.TryLockThread(c.ctx, c.convID)
	jobs, err := c.queue.EndedJobs(c.ctx, c.owner, 10)
	if !free || err != nil || len(jobs) != 1 {
		t.Fatalf("ended jobs %v, %v", jobs, err)
	}
	turn, ready, err := c.run.PreparePendingSteer(runner.WithThreadLockHeld(c.ctx), c.convID, jobs[0].FanoutKey)
	if err != nil || !ready {
		t.Fatalf("ready %v, %v", ready, err)
	}
	live := map[string]string{} // file name → the call its card is on
	for ev, err := range turn {
		if err != nil {
			t.Fatal(err)
		}
		if card := ev.Actions.ArtifactDelta; card != nil {
			live[card["filename"].(string)] = card["tool_call_id"].(string)
		}
	}
	unlock()

	if len(live) != 2 || live["confronto.xlsx"] == "" || live["grafico.png"] == "" {
		t.Fatalf("live cards %v, want the two files", live)
	}
	if strings.Contains(record, "/run/secret") || strings.Contains(record, c.runDir) {
		t.Errorf("the result names a path: %s", record)
	}
	stored, err := c.files.svc.ListForThread(c.ctx, c.owner, c.convID)
	if err != nil || len(stored) != 2 {
		t.Fatalf("the chat has %d files, %v; want two", len(stored), err)
	}
	for _, file := range stored {
		if file.ToolCallID != live[file.FileName] || file.Status != assets.StatusAccepted {
			t.Errorf("%s reloads on the call %q as %s, was live on %q", file.FileName, file.ToolCallID, file.Status, live[file.FileName])
		}
	}
	if n := c.count(`SELECT count(*) FROM aura.assets WHERE identity_id = $1`, c.owner); n != 2 {
		t.Errorf("the library has %d rows, want one a file", n)
	}
	if untouched, err := stranger.files.svc.GetForIdentity(stranger.ctx, foreign.ID, stranger.owner); err != nil || untouched.ToolCallID != "" {
		t.Errorf("the other person's file is now %+v, %v", untouched, err)
	}
}
