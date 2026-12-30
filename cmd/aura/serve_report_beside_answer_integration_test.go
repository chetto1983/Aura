//go:build db_integration

package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/steer"
)

// meanwhile is a tool during whose call something else happens.
type meanwhile func()

func (meanwhile) Spec() tools.Spec {
	return tools.Spec{Name: "meanwhile", Summary: "x", Parameters: json.RawMessage(`{"type":"object"}`)}
}

func (m meanwhile) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	m()
	return tools.ToolResult{Preview: "letto", Bytes: 5}, nil
}

func steersQueued(t *testing.T, pool *pgxpool.Pool, owner, conversationID string) (n int) {
	t.Helper()
	if err := db.WithIdentityTxRaw(t.Context(), pool, owner, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT count(*) FROM aura.steer_queue WHERE conversation_id = $1`, conversationID).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// besideAnswer is a chat on the real runner and stores, and the scheduler that tells its results there.
type besideAnswer struct {
	t        *testing.T
	ctx      context.Context
	homes    conversationRecorder
	pool     *pgxpool.Pool
	owner    string
	convID   string
	run      *runner.Runner
	dispatch *cron.Dispatch
	job      *jobStub
}

// newBesideAnswer has the model answer with rounds, and during happen in each call of "meanwhile".
func newBesideAnswer(t *testing.T, during func(*besideAnswer), client llm.Client) *besideAnswer {
	t.Helper()
	homes, pool, owner, convID := taskHomes(t)
	ctx := identityctx.WithIdentityID(t.Context(), owner)
	if err := conversations.InitEncoder(); err != nil {
		t.Fatal(err)
	}
	if err := homes.store.SetTitleIfNull(ctx, convID, "Offerta"); err != nil {
		t.Fatal(err)
	}
	b := &besideAnswer{t: t, ctx: ctx, homes: homes, pool: pool, owner: owner, convID: convID, job: &jobStub{}}
	reg := tools.NewRegistry()
	reg.Register(tools.TextResponse{})
	reg.Register(meanwhile(func() { during(b) }))
	b.run = runner.New(runner.Deps{
		Conv: homes.store, Pause: askuser.New(pool), Steer: steer.NewPostgresStore(pool, steer.Config{}),
		Registry: reg, Identity: memIdentityStore{}, CacheMetrics: memCacheMetricStore{}, ToolInvocations: memToolInvocationStore{},
		Client: client, LLM: llm.Config{Model: "test", ContextWindow: 1000000, MaxOutputTokens: 32768, TotalTimeoutSec: 120},
	})
	b.dispatch = cron.NewDispatch(map[cron.TaskKind]cron.Handler{cron.KindReminder: b.job, cron.KindAgentJob: b.job},
		cron.DispatchDeps{Store: cron.New(pool), ConversationRecorder: homes, TaskConversations: homes, Turns: b.run})
	return b
}

// ends runs a job asked for in the chat, which says said, to its end.
func (b *besideAnswer) ends(kind cron.TaskKind, conversationID, said string) cron.IdentityRun {
	b.t.Helper()
	b.job.kind, b.job.said = kind, said
	_, run, err := runTaskOn(b.t, b.dispatch, b.pool, scheduleTask(b.t, b.pool, b.owner, conversationID, kind))
	if err != nil || run.Status != "completed" {
		b.t.Errorf("the job ended as %q, %v", run.Status, err)
	}
	return run
}

func (b *besideAnswer) write(message string) {
	b.t.Helper()
	if _, err := drainForPause(b.run.Turn(b.ctx, b.convID, &message)); err != nil {
		b.t.Error(err)
	}
}

// holds is what the person reads in a conversation, loaded anew, once it has at least n turns.
func (b *besideAnswer) holds(conversationID string, n int) []string {
	b.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		turns := turnsOf(b.t, b.homes, b.owner, conversationID)
		if len(turns) >= n || time.Now().After(deadline) {
			for i, turn := range turns {
				turns[i] = agent.PlainRecord(turn)
				if strings.Contains(turn, "source=\"meanwhile\"") {
					turns[i] = "letto"
				}
			}
			return turns
		}
	}
}

func answeredOverATool() *agenttest.FakeClient {
	// The words beside a call are shown while it runs, and not stored: none lights the chat's dot.
	announced := agenttest.ToolCallTurn(agenttest.MakeToolCall(uuid.NewString(), "meanwhile", `{}`))
	announced.Chunks = append([]llm.Chunk{{Text: "Guardo subito…"}}, announced.Chunks...)
	return agenttest.NewFakeClient(
		announced,
		agenttest.TextChunks("stop", "Ecco la risposta."),
		agenttest.TextChunks("stop", "Un'altra risposta."),
	)
}

// Jobs that end while Aura answers in their chat leave the answer as it is: no model call reads their
// results or starts for them, and they stand after it, once each, in the order they ended. The jobs
// themselves are over meanwhile, and a result of another chat is written.
func TestResultsLeaveTheRunningAnswerAlone(t *testing.T) {
	client := answeredOverATool()
	queued, main := -1, ""
	b := newBesideAnswer(t, func(b *besideAnswer) {
		b.ends(cron.KindAgentJob, b.convID, "Le notizie del giorno")
		b.ends(cron.KindReminder, b.convID, "innaffia il basilico")
		main = b.ends(cron.KindReminder, "", "chiama il medico").OriginConversationID
		queued = steersQueued(b.t, b.pool, b.owner, b.convID)
		if got := b.holds(main, 1); !slices.Equal(got, []string{"chiama il medico"}) {
			b.t.Errorf("during the answer the main chat holds %q", got)
		}
	}, client)
	b.write("Come va l'offerta?")

	if queued != 0 || client.CallCount() != 2 {
		t.Errorf("%d steers queued and %d model calls, want none and the answer's two", queued, client.CallCount())
	}
	want := []string{"Come va l'offerta?", "", "letto", "Ecco la risposta.", "Le notizie del giorno", "innaffia il basilico"}
	if got := b.holds(b.convID, len(want)); !slices.Equal(got, want) {
		t.Errorf("the chat holds %q, want %q", got, want)
	}
	for _, request := range client.RecordedRequests() {
		if raw, _ := json.Marshal(request.Messages); strings.Contains(string(raw), "Le notizie del giorno") {
			t.Error("a result entered the running answer")
		}
	}

	b.write("Grazie")
	want = append(want, "Grazie", "Un'altra risposta.")
	if got := b.holds(b.convID, len(want)); !slices.Equal(got, want) {
		t.Errorf("after the next message the chat holds %q, want %q", got, want)
	}
}

// A person who writes again as soon as they are answered does not push the result back: it stands
// after the first answer.
func TestAResultComesBeforeThePersonsNextMessages(t *testing.T) {
	rounds := []agenttest.FakeTurn{agenttest.ToolCallTurn(agenttest.MakeToolCall(uuid.NewString(), "meanwhile", `{}`))}
	want := []string{"Primo", "", "letto", "Risposta", "innaffia il basilico"}
	for range 5 {
		want = append(want, "Ancora", "Risposta")
	}
	for range 6 {
		rounds = append(rounds, agenttest.TextChunks("stop", "Risposta"))
	}
	b := newBesideAnswer(t, func(b *besideAnswer) { b.ends(cron.KindReminder, b.convID, "innaffia il basilico") }, agenttest.NewFakeClient(rounds...))
	b.write("Primo")
	for range 5 {
		time.Sleep(100 * time.Millisecond)
		b.write("Ancora")
	}
	if got := b.holds(b.convID, len(want)); !slices.Equal(got, want) {
		t.Errorf("the chat holds %q, want %q", got, want)
	}
}

// Aura closing does not wait for the answer: what waits for it is written at once, on a context that
// outlives the job's, and the answer that goes on is stored after it.
func TestAuraClosingWritesAResultThatWaits(t *testing.T) {
	b := newBesideAnswer(t, func(b *besideAnswer) {
		b.ends(cron.KindReminder, b.convID, "innaffia il basilico")
		if got := b.holds(b.convID, 0); slices.Contains(got, "innaffia il basilico") {
			b.t.Errorf("during the answer the chat holds %q", got)
		}
		stop, cancel := context.WithTimeout(b.ctx, backgroundStopTimeout)
		defer cancel()
		if err := b.dispatch.WriteWaiting(stop); err != nil {
			b.t.Error(err)
		}
		if got := b.holds(b.convID, 0); !slices.Contains(got, "innaffia il basilico") {
			b.t.Errorf("with Aura closing the chat holds %q", got)
		}
	}, answeredOverATool())
	b.write("Come va l'offerta?")
	if got := b.holds(b.convID, 5); len(got) != 5 || got[4] != "Ecco la risposta." {
		t.Errorf("the chat holds %q", got)
	}
}

// slowShares is a deletion that takes its time, as one that drops shared files does.
type slowShares struct{}

func (slowShares) RevokeConversationShares(context.Context, string, string) error {
	time.Sleep(200 * time.Millisecond)
	return nil
}

// A chat deleted while Aura answers there ends the answer, and the deletion goes on for a while: the
// result that waited is in the main chat, where its run and its task say it is.
func TestAResultOutlivesAChatDeletedWhileItWaits(t *testing.T) {
	var run cron.IdentityRun
	b := newBesideAnswer(t, func(b *besideAnswer) {
		run = b.ends(cron.KindReminder, b.convID, "innaffia il basilico")
		go func() {
			if n, err := b.run.DeleteConversationLifecycle(b.ctx, b.owner, b.convID); err != nil || n != 1 {
				b.t.Errorf("deleted %d chats, %v", n, err)
			}
		}()
		time.Sleep(50 * time.Millisecond)
	}, answeredOverATool())
	b.run.SetShareRevoker(slowShares{})
	_, _ = drainForPause(b.run.Turn(b.ctx, b.convID, new("Come va l'offerta?")))

	main, err := b.homes.MainConversation(b.ctx, b.owner)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.holds(main, 1); !slices.Equal(got, []string{"innaffia il basilico"}) {
		t.Errorf("the main chat holds %q", got)
	}
	tasks := cron.New(b.pool)
	after, err := tasks.GetIdentityRun(b.ctx, b.owner, run.ID)
	if err != nil || after.OriginConversationID != main {
		t.Errorf("the run is in %s, %v; want %s", after.OriginConversationID, err, main)
	}
	if task, err := tasks.GetTask(b.ctx, run.TaskID); err != nil || task.OriginConversationID != main {
		t.Errorf("the task is in %s, %v; want %s", task.OriginConversationID, err, main)
	}
}

// heldShares is a deletion that stops halfway until it is let go on.
type heldShares struct{ reached, goOn chan struct{} }

func (h heldShares) RevokeConversationShares(context.Context, string, string) error {
	close(h.reached)
	<-h.goOn
	return nil
}

// A job that ends while its chat is being deleted, with no answer running there, is told in the main
// chat, and no message of the person's starts an answer in the chat about to go.
func TestAResultOutlivesAChatBeingDeleted(t *testing.T) {
	b := newBesideAnswer(t, func(*besideAnswer) {}, agenttest.NewFakeClient())
	half := heldShares{reached: make(chan struct{}), goOn: make(chan struct{})}
	b.run.SetShareRevoker(half)
	deleted := make(chan error, 1)
	go func() {
		_, err := b.run.DeleteConversationLifecycle(b.ctx, b.owner, b.convID)
		deleted <- err
	}()
	<-half.reached
	b.ends(cron.KindReminder, b.convID, "innaffia il basilico")
	if unlock, free := b.run.TryLockThread(b.ctx, b.convID); free {
		unlock()
		t.Error("an answer could start in a chat about to go")
	}
	close(half.goOn)
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}

	main, err := b.homes.MainConversation(b.ctx, b.owner)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.holds(main, 1); !slices.Equal(got, []string{"innaffia il basilico"}) {
		t.Errorf("the main chat holds %q", got)
	}
}
