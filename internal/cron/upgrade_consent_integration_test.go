//go:build db_integration

package cron

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// upgradeTask is one scheduler row before 0166 and what 0166 leaves of it.
type upgradeTask struct {
	id, kind, status, reason, owner string
	consented                       bool
	wantStatus, wantReason          string
	wantEvents                      int
}

func seedUpgradeTask(t *testing.T, ctx context.Context, pool *pgxpool.Pool, task upgradeTask) {
	t.Helper()
	var reason any
	if task.reason != "" {
		reason = task.reason
	}
	if _, err := pool.Exec(ctx, `INSERT INTO aura.scheduler_tasks
		(id, kind, schedule_kind, every_minutes, tz, payload, status, paused_reason, next_run_at, notify_route, identity_id)
		VALUES ($1, $2, 'every', 60, 'UTC', '{"goal":"[aura-misura] upgrade"}'::jsonb, $3, $4, now(), 'none', $5)`,
		task.id, task.kind, task.status, reason, task.owner); err != nil {
		t.Fatalf("seed %s: %v", task.id, err)
	}
	if task.consented {
		if _, err := pool.Exec(ctx, `INSERT INTO aura.scheduler_task_consents (task_id, identity_id, tool, tried)
			VALUES ($1, $2::uuid, 'web_fetch', true)`, task.id, task.owner); err != nil {
			t.Fatalf("seed consent of %s: %v", task.id, err)
		}
	}
}

func assertUpgraded(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tasks []upgradeTask) {
	t.Helper()
	for _, task := range tasks {
		var status string
		var reason *string
		var events int
		if err := pool.QueryRow(ctx, `SELECT status, paused_reason,
			(SELECT count(*) FROM aura.scheduler_task_consent_events e
				WHERE e.task_id = t.id AND e.kind = 'upgraded_paused' AND e.source = 'migration' AND e.actor = 'migration')
			FROM aura.scheduler_tasks t WHERE id = $1`, task.id).Scan(&status, &reason, &events); err != nil {
			t.Fatalf("read %s: %v", task.id, err)
		}
		got := ""
		if reason != nil {
			got = *reason
		}
		if status != task.wantStatus || got != task.wantReason || events != task.wantEvents {
			t.Errorf("%s %s/%s: now %s/%q with %d events, want %s/%q with %d",
				task.kind, task.status, task.reason, status, got, events, task.wantStatus, task.wantReason, task.wantEvents)
		}
	}
}

// Every agent_job scheduled before the consent stops until a chat trial schedules it again: an
// active or paused one pauses for its consent with one upgraded_paused event, a pending one is
// cancelled, and a task born from a trial card, any other kind and a finished task are left alone.
// The upgrade is idempotent, and its down restores 0150's CHECK.
func TestTheUpgradePausesEveryAgentJobForConsent(t *testing.T) {
	migrateURL := disposableMigrateURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	positionDisposableMigration(t, ctx, migrateURL, 165)
	pool, err := db.Open(ctx, &db.Config{URL: migrateURL})
	if err != nil {
		t.Fatalf("open disposable database: %v", err)
	}
	defer pool.Close()

	owner := uuid.NewString()
	tasks := []upgradeTask{
		{kind: "agent_job", status: "active", owner: owner, wantStatus: "paused", wantReason: "consent", wantEvents: 1},
		{kind: "agent_job", status: "paused", reason: "operator", owner: owner, wantStatus: "paused", wantReason: "consent", wantEvents: 1},
		{kind: "agent_job", status: "paused", reason: "failures", owner: owner, wantStatus: "paused", wantReason: "consent", wantEvents: 1},
		// A deactivated identity's task becomes a consent pause too: the purge deletes it by
		// owner whatever its reason, and only the board reads the reason.
		{kind: "agent_job", status: "paused", reason: "identity_deactivated", owner: owner, wantStatus: "paused", wantReason: "consent", wantEvents: 1},
		{kind: "agent_job", status: "active", owner: "local", wantStatus: "paused", wantReason: "consent"},
		{kind: "agent_job", status: "active", owner: owner, consented: true, wantStatus: "active"},
		{kind: "agent_job", status: "pending_approval", owner: owner, wantStatus: "cancelled"},
		{kind: "agent_job", status: "cancelled", owner: owner, wantStatus: "cancelled"},
		{kind: "reminder", status: "active", owner: owner, wantStatus: "active"},
		{kind: "reminder", status: "paused", reason: "operator", owner: owner, wantStatus: "paused", wantReason: "operator"},
	}
	for i := range tasks {
		tasks[i].id = uuid.NewString()
		seedUpgradeTask(t, ctx, pool, tasks[i])
	}

	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("apply 0166: %v", err)
	}
	assertUpgraded(t, ctx, pool, tasks)

	up, err := os.ReadFile("../db/migrations/0166_agent_job_consent_upgrade.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(up)); err != nil {
		t.Fatalf("apply 0166's body again: %v", err)
	}
	assertUpgraded(t, ctx, pool, tasks)

	if err := db.MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("revert 0166: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE aura.scheduler_tasks SET paused_reason = 'consent' WHERE id = $1`, tasks[1].id); err == nil {
		t.Fatal("0166's down left 'consent' in the paused_reason CHECK")
	}
	var reason string
	if err := pool.QueryRow(ctx, `SELECT paused_reason FROM aura.scheduler_tasks WHERE id = $1`, tasks[0].id).Scan(&reason); err != nil || reason != "operator" {
		t.Fatalf("after the down a consent pause reads %q (%v), want operator", reason, err)
	}
	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("re-apply 0166: %v", err)
	}
	assertUpgraded(t, ctx, pool, tasks)
}

func consentPausedTask(t *testing.T, s *Store, pool *pgxpool.Pool) Task {
	t.Helper()
	call := "call-" + uuid.NewString()
	dropTaskAfter(t, pool, call)
	task, err := s.CreateTask(consentCtx(t), consentTaskParams(call))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(consentCtx(t), `UPDATE aura.scheduler_tasks SET status = 'paused', paused_reason = 'consent'
		WHERE id = $1`, task.ID); err != nil {
		t.Fatalf("pause for consent: %v", err)
	}
	return task
}

// Only the operator's re-approval lifts a consent pause: the store's resume, which the cockpit,
// the CLI and the task tool all call, refuses it, even two at once, and the row stays paused.
func TestResumeNeverClearsAConsentPause(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	task := consentPausedTask(t, s, pool)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { _, errs[i] = s.ResumeTask(consentCtx(t), task.ID, time.Now()) })
	}
	wg.Wait()
	for _, err := range errs {
		if !errors.Is(err, ErrResumeNeedsReapproval) {
			t.Fatalf("resume of a consent pause = %v, want ErrResumeNeedsReapproval", err)
		}
	}
	id, err := db.ParseUUID("task", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.q.ResumeTaskRow(consentCtx(t), sqlc.ResumeTaskRowParams{ID: id, NextRunAt: tsOrNull(time.Now().Add(time.Hour))}); err != nil || n != 0 {
		t.Fatalf("ResumeTaskRow on a consent pause = %d, %v; want no row", n, err)
	}
	got, err := s.GetTask(consentCtx(t), task.ID)
	if err != nil || got.Status != "paused" || got.PausedReason != PausedByConsent {
		t.Fatalf("task after the resumes = %+v, %v; want still paused for its consent", got, err)
	}

	if _, err := pool.Exec(consentCtx(t), `UPDATE aura.scheduler_tasks SET paused_reason = 'operator' WHERE id = $1`, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResumeTask(consentCtx(t), task.ID, time.Now()); err != nil {
		t.Fatalf("an operator's pause no longer resumes: %v", err)
	}
}
