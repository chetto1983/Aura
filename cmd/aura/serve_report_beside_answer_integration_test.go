//go:build db_integration

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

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

// A job that ends while Aura answers in its chat leaves the answer as it is: its report is written
// there once, and no model call reads it or starts for it.
func TestAReportLeavesTheRunningAnswerAlone(t *testing.T) {
	homes, pool, owner, convID := taskHomes(t)
	ctx := identityctx.WithIdentityID(t.Context(), owner)
	if err := conversations.InitEncoder(); err != nil {
		t.Fatal(err)
	}
	if err := homes.store.SetTitleIfNull(ctx, convID, "Offerta"); err != nil {
		t.Fatal(err)
	}
	task := scheduleTask(t, pool, owner, convID, cron.KindAgentJob)
	queued := -1
	reg := tools.NewRegistry()
	reg.Register(tools.TextResponse{})
	reg.Register(meanwhile(func() {
		if _, _, err := runTaskOnce(t, homes, pool, task, &jobStub{kind: cron.KindAgentJob, said: "Le notizie del giorno"}); err != nil {
			t.Error(err)
		}
		queued = steersQueued(t, pool, owner, convID)
	}))
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall(uuid.NewString(), "meanwhile", `{}`)),
		agenttest.TextChunks("stop", "Ecco la risposta."),
		agenttest.TextChunks("stop", "Una seconda risposta che nessuno ha chiesto."),
	)
	run := runner.New(runner.Deps{
		Conv: homes.store, Pause: askuser.New(pool), Steer: steer.NewPostgresStore(pool, steer.Config{}),
		Registry: reg, Identity: memIdentityStore{}, CacheMetrics: memCacheMetricStore{}, ToolInvocations: memToolInvocationStore{},
		Client: client, LLM: llm.Config{Model: "test", ContextWindow: 1000000, MaxOutputTokens: 32768, TotalTimeoutSec: 120},
	})
	if _, err := drainForPause(run.Turn(ctx, convID, new("Come va l'offerta?"))); err != nil {
		t.Fatal(err)
	}

	if queued != 0 || client.CallCount() != 2 {
		t.Errorf("%d steers queued and %d model calls, want none and the answer's two", queued, client.CallCount())
	}
	for _, request := range client.RecordedRequests() {
		if raw, _ := json.Marshal(request.Messages); strings.Contains(string(raw), "Le notizie del giorno") {
			t.Error("the report entered the running answer")
		}
	}
	turns := turnsOf(t, homes, owner, convID)
	for text, want := range map[string]int{"Le notizie del giorno": 1, "Ecco la risposta.": 1, "seconda risposta": 0} {
		if got := strings.Count(strings.Join(turns, "\n"), text); got != want {
			t.Errorf("the chat holds %q %d times, want %d", text, got, want)
		}
	}
}
