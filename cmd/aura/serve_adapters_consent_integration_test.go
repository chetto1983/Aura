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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
)

// trialSpec is a tool of the evidence registry: the PIM's send_email and the built-in fetch.
type trialSpec struct{ spec tools.Spec }

func (s trialSpec) Spec() tools.Spec { return s.spec }
func (trialSpec) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	return tools.ToolResult{}, nil
}

func trialRegistry() *tools.Registry {
	reg := tools.NewRegistry()
	reg.Register(trialSpec{tools.Spec{Name: "web_fetch", Parameters: json.RawMessage(`{"type":"object"}`)}})
	reg.Register(trialSpec{tools.Spec{Name: "calendar__send_email", Mutating: true, MCPServer: "calendar",
		TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: "send_email", Parameters: json.RawMessage(`{"type":"object"}`)}})
	return reg
}

// trialRow appends one ledger end row to the conversation.
func trialRow(t *testing.T, pool *pgxpool.Pool, conversation, tool, status, args string, at time.Time, meta string) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `INSERT INTO aura.tool_invocations
		(conversation_id, request_id, tool_call_id, tool_name, event_kind, seq, ts, started_at, ended_at, status, args_raw, meta)
		VALUES ($1, $2, $3, $4, 'end', 1, $5, $5, $5, $6, $7, $8::jsonb)`,
		conversation, uuid.NewString(), "call-"+uuid.NewString()[:8], tool, at, status, args, meta)
	if err != nil {
		t.Fatalf("ledger row: %v", err)
	}
}

// What a chat trial ran is read back as the card reads it: ok calls of this conversation within
// the window, resolved immediate drafts; never a scheduled run's rows, a failed call, an older
// call, another conversation's or a draft still pending.
func TestTrialEvidenceReadsOnlyTheChatTrial(t *testing.T) {
	pool := bootstrapMigratedPool(t)
	ctx := context.Background()
	owner := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user')`, owner, "trial-"+owner); err != nil {
		t.Fatalf("seed identity: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM aura.identities WHERE id = $1`, owner) })
	convs := conversations.New(pool, conversations.Config{})
	conversation, other := uuid.NewString(), uuid.NewString()
	for _, id := range []string{conversation, other} {
		if _, err := convs.Create(ctx, conversations.CreateParams{ID: id, IdentityID: owner, Model: "m"}); err != nil {
			t.Fatalf("create conversation: %v", err)
		}
	}
	now := time.Now()
	trialRow(t, pool, conversation, "web_fetch", "ok", `{"url":"https://blog.go.dev/x"}`, now, `{}`)
	trialRow(t, pool, conversation, "web_fetch", "ok", `{"url":"https://www.ansa.it/"}`, now, `{"unobserved":true,"scheduled_run_id":"run-1"}`)
	trialRow(t, pool, conversation, "web_fetch", "error", `{"url":"https://example.org/"}`, now, `{}`)
	trialRow(t, pool, conversation, "web_fetch", "ok", `{"url":"https://old.example.net/"}`, now.Add(-48*time.Hour), `{}`)
	trialRow(t, pool, other, "web_fetch", "ok", `{"url":"https://other.example.com/"}`, now, `{}`)

	drafts := messagedrafts.NewStore(pool)
	draft := func(args string) messagedrafts.Draft {
		d, err := drafts.Create(ctx, messagedrafts.DraftInput{
			IdentityID: owner, ConversationID: conversation, ToolCallID: "call-" + uuid.NewString()[:8],
			Target: messagedrafts.EmailTarget(), RegisteredToolName: "calendar__send_email",
			OriginalArgs: json.RawMessage(args), ExpiresAt: now.Add(30 * time.Minute),
		})
		if err != nil {
			t.Fatalf("create draft: %v", err)
		}
		return d
	}
	declined := draft(`{"accountId":"a","to":["Davide@Example.com"],"subject":"s","body":"b"}`)
	if _, err := drafts.Decline(ctx, owner, declined.ID); err != nil {
		t.Fatalf("decline: %v", err)
	}
	draft(`{"accountId":"a","to":["pending@example.com"],"subject":"s","body":"b"}`)

	reader := trialEvidence{pool: pool, reg: trialRegistry()}
	got, err := reader.TrialEvidence(identityctx.WithIdentityID(ctx, owner), conversation, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("trial evidence: %v", err)
	}
	want := []consent.Evidence{
		{Tool: "calendar__send_email", Recipients: []string{"davide@example.com"}},
		{Tool: "web_fetch", Domains: []string{"go.dev"}},
	}
	slices.SortFunc(got, func(a, b consent.Evidence) int { return strings.Compare(a.Tool, b.Tool) })
	if !slices.EqualFunc(got, want, evidenceEqual) {
		t.Fatalf("evidence = %+v, want %+v", got, want)
	}
	if _, err := reader.TrialEvidence(ctx, "not-a-uuid", now); err == nil {
		t.Fatal("a conversation id that is not a uuid read evidence")
	}

	// The accepted card's create goes through the adapter with its consent, in the owner's name.
	store := newCronTaskStore(pool, convs)
	in := tools.CreateTaskInput{
		Kind: "agent_job", ScheduleKind: "cron", CronExpr: "30 7 * * *", TZ: "Europe/Rome",
		Payload: []byte(`{"goal":"[aura-misura] go.dev"}`), NotifyRoute: "none", Status: "active", NextRunAt: now.Add(time.Hour),
		OriginConversationID: conversation, OriginToolCallID: "call-card",
		Consent:       []consent.Subject{{Tool: "web_fetch", Domains: []string{"go.dev"}, Tried: true}},
		ConsentSource: "pause-1", ConsentGrantedBy: owner,
	}
	created, err := store.CreateScheduledTask(identityctx.WithIdentityID(ctx, owner), in)
	if err != nil || created.Status != "active" {
		t.Fatalf("create with consent = %+v, %v", created, err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM aura.scheduler_tasks WHERE id = $1`, created.ID)
	})
	var rows int
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.current_identity', $1, true)`, owner); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM aura.scheduler_task_consents c
		JOIN aura.scheduler_task_consent_events e ON e.task_id = c.task_id AND e.tool = c.tool AND e.kind = 'granted'
		WHERE c.task_id = $1 AND e.source = 'pause-1' AND e.actor = $2`, created.ID, owner).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("%d consent rows with their granted event (%v), want 1", rows, err)
	}
}

func evidenceEqual(a, b consent.Evidence) bool {
	return a.Tool == b.Tool && a.Action == b.Action && slices.Equal(a.Recipients, b.Recipients) && slices.Equal(a.Domains, b.Domains)
}
