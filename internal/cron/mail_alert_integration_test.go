//go:build db_integration

package cron

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/db"
)

func mailAlertParams(t *testing.T, identityID string) CreateTaskParams {
	t.Helper()
	spec, err := ParseSchedule(string(KindEvery), "", MinScheduleEveryMinutes, time.Time{}, "Europe/Rome")
	if err != nil {
		t.Fatalf("ParseSchedule: %v", err)
	}
	return CreateTaskParams{
		Kind: KindMailAlert, Spec: spec, Payload: []byte(`{"text":"Posta importante"}`),
		NextRunAt: time.Now().Add(time.Hour), NotifyRoute: string(RouteStdout), IdentityID: identityID,
	}
}

// Two clicks, or two tabs, must not leave a person with two alert tasks reading one inbox.
func TestTheDatabaseKeepsOneLiveMailAlertPerIdentity(t *testing.T) {
	pool := migratedPool(t)
	store := New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	create := func(identityID string) (Task, error) {
		task, err := store.CreateTask(ctx, mailAlertParams(t, identityID))
		if err == nil {
			t.Cleanup(func() { cleanupTask(t, pool, task.ID) })
		}
		return task, err
	}

	owner := uuid.NewString()
	first, err := create(owner)
	if err != nil {
		t.Fatalf("first alert task: %v", err)
	}
	if _, err := create(owner); !db.IsUniqueViolation(err) {
		t.Fatalf("a second alert task of one identity: %v", err)
	}
	tidy, err := store.CreateTask(ctx, tidyParams(t, owner))
	if err != nil {
		t.Fatalf("the same identity's tidy: %v", err)
	}
	t.Cleanup(func() { cleanupTask(t, pool, tidy.ID) })
	if err := store.PauseTask(ctx, first.ID); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if _, err := create(owner); !db.IsUniqueViolation(err) {
		t.Fatalf("an alert task switched off must still hold its slot: %v", err)
	}
	if err := store.CancelTask(ctx, first.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := create(owner); err != nil {
		t.Fatalf("a cancelled alert task must free its slot: %v", err)
	}
}

// The down removes the alert tasks and their runs, so the narrowed kind list can come back over
// them, and takes the ledger and the settings with it.
func TestTheMailAlertKindMigratesBothWays(t *testing.T) {
	migrateURL := disposableMigrateURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	positionDisposableMigration(t, ctx, migrateURL, 175)
	pool, err := db.Open(ctx, &db.Config{URL: migrateURL})
	if err != nil {
		t.Fatalf("open disposable database: %v", err)
	}
	defer pool.Close()
	store := New(pool)
	task, err := store.CreateTask(ctx, mailAlertParams(t, uuid.NewString()))
	if err != nil {
		t.Fatalf("create under 0175: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO aura.agent_job_runs (id, task_id, status) VALUES ($1, $2, 'completed')`,
		uuid.NewString(), task.ID); err != nil {
		t.Fatalf("a run of it: %v", err)
	}

	if err := db.MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("revert 0175 over a live alert task: %v", err)
	}
	var left int
	var ledger, settings *string
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM aura.scheduler_tasks WHERE kind = 'mail_alert'),
		to_regclass('aura.mail_alert_ledger')::text, to_regclass('aura.mail_alert_settings')::text`).Scan(&left, &ledger, &settings); err != nil {
		t.Fatal(err)
	}
	if left != 0 || ledger != nil || settings != nil {
		t.Fatalf("the down left %d alert tasks, ledger %v, settings %v", left, ledger, settings)
	}
	if _, err := store.CreateTask(ctx, mailAlertParams(t, uuid.NewString())); err == nil {
		t.Fatal("the reverted schema still admits a mail_alert")
	}
	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("re-apply 0175: %v", err)
	}
	if _, err := store.CreateTask(ctx, mailAlertParams(t, uuid.NewString())); err != nil {
		t.Fatalf("create after re-applying 0175: %v", err)
	}
}

// I3: the switch moves a live alert task's delivery when the person links or unlinks Telegram. A
// cockpit delivery names no conversation, so the task opens its own at its next run.
func TestAMailAlertMovesItsDelivery(t *testing.T) {
	pool := migratedPool(t)
	store := New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	task, err := store.CreateTask(ctx, mailAlertParams(t, uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupTask(t, pool, task.ID) })

	thread := uuid.NewString()
	if err := store.SetTaskDelivery(ctx, task.ID, string(RouteTelegram), thread, []int64{42}); err != nil {
		t.Fatalf("move to telegram: %v", err)
	}
	got, err := store.GetTask(ctx, task.ID)
	if err != nil || got.NotifyRoute != "telegram" || got.OriginConversationID != thread || !slices.Equal(got.TelegramRecipients, []int64{42}) || got.Status != "active" {
		t.Fatalf("task = %+v, %v", got, err)
	}
	if err := store.PauseTask(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTaskDelivery(ctx, task.ID, string(RouteStdout), "", nil); err != nil {
		t.Fatalf("move back to the cockpit: %v", err)
	}
	got, err = store.GetTask(ctx, task.ID)
	if err != nil || got.NotifyRoute != "stdout" || got.OriginConversationID != "" || got.TelegramRecipients != nil || got.Status != "paused" {
		t.Fatalf("task = %+v, %v", got, err)
	}
	if err := store.CancelTask(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTaskDelivery(ctx, task.ID, string(RouteStdout), "", nil); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("a cancelled task's delivery moved: %v", err)
	}
}

// 0176 only adds a column with a default, so it reverts and re-applies over a person's settings.
func TestTheMailAlertKnownAccountsMigrateBothWays(t *testing.T) {
	migrateURL := disposableMigrateURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	positionDisposableMigration(t, ctx, migrateURL, 176)
	pool, err := db.Open(ctx, &db.Config{URL: migrateURL})
	if err != nil {
		t.Fatalf("open disposable database: %v", err)
	}
	defer pool.Close()
	owner := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, 'known-accounts', 'user')`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO aura.mail_alert_settings (identity_id, sentence, known_accounts) VALUES ($1, 'clienti', '{a1}')`, owner); err != nil {
		t.Fatalf("a settings row under 0176: %v", err)
	}
	if err := db.MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("revert 0176: %v", err)
	}
	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("re-apply 0176: %v", err)
	}
	var sentence string
	var known []string
	if err := pool.QueryRow(ctx, `SELECT sentence, known_accounts FROM aura.mail_alert_settings WHERE identity_id = $1`, owner).Scan(&sentence, &known); err != nil {
		t.Fatal(err)
	}
	if sentence != "clienti" || len(known) != 0 {
		t.Fatalf("after 0176 both ways: sentence %q, known %v", sentence, known)
	}
}

// 0177 and 0178 only add columns, so they revert and re-apply over a person's settings: the next
// tick reads the tags again and the day's call count starts from none.
func TestTheMailAlertJudgeColumnsMigrateBothWays(t *testing.T) {
	migrateURL := disposableMigrateURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	positionDisposableMigration(t, ctx, migrateURL, 178)
	pool, err := db.Open(ctx, &db.Config{URL: migrateURL})
	if err != nil {
		t.Fatalf("open disposable database: %v", err)
	}
	defer pool.Close()
	owner := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, 'judge-columns', 'user')`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO aura.mail_alert_settings (identity_id, sentence, tags_read_at, model_calls, model_calls_since)
		VALUES ($1, 'clienti', now(), 7, now())`, owner); err != nil {
		t.Fatalf("a settings row under 0178: %v", err)
	}
	if err := db.MigrateSteps(ctx, migrateURL, -2); err != nil {
		t.Fatalf("revert 0178 and 0177: %v", err)
	}
	if err := db.MigrateSteps(ctx, migrateURL, 2); err != nil {
		t.Fatalf("re-apply 0177 and 0178: %v", err)
	}
	var sentence string
	var readAt, callsSince *time.Time
	var calls int
	if err := pool.QueryRow(ctx, `SELECT sentence, tags_read_at, model_calls, model_calls_since FROM aura.mail_alert_settings WHERE identity_id = $1`,
		owner).Scan(&sentence, &readAt, &calls, &callsSince); err != nil {
		t.Fatal(err)
	}
	if sentence != "clienti" || readAt != nil || calls != 0 || callsSince != nil {
		t.Fatalf("after 0177 and 0178 both ways: sentence %q, tags read at %v, calls %d since %v", sentence, readAt, calls, callsSince)
	}
}
