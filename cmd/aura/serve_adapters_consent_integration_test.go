//go:build db_integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
)

// The accepted card's create goes through the adapter with its consent, in the owner's name: one
// consent row with its granted event, sourced from the card's pause token.
func TestAnAcceptedCardCreatesItsConsentInTheOwnersName(t *testing.T) {
	pool := bootstrapMigratedPool(t)
	ctx := context.Background()
	owner := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user')`, owner, "consent-"+owner); err != nil {
		t.Fatalf("seed identity: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM aura.identities WHERE id = $1`, owner) })
	convs := conversations.New(pool, conversations.Config{})
	conversation := uuid.NewString()
	if _, err := convs.Create(ctx, conversations.CreateParams{ID: conversation, IdentityID: owner, Model: "m"}); err != nil {
		t.Fatalf("create conversation: %v", err)
	}

	store := newCronTaskStore(pool, convs)
	in := tools.CreateTaskInput{
		Kind: "agent_job", ScheduleKind: "cron", CronExpr: "30 7 * * *", TZ: "Europe/Rome",
		Payload: []byte(`{"goal":"[aura-misura] go.dev"}`), NotifyRoute: "none", Status: "active", NextRunAt: time.Now().Add(time.Hour),
		OriginConversationID: conversation, OriginToolCallID: "call-card",
		Consent:       []consent.Subject{{Tool: "calendar__send_email", Recipients: []string{"davide@example.com"}}},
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
