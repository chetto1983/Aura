//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"
)

// 0190 adds the followed conversations and their sweep's kind, one live sweep per identity. Down
// takes the sweeps before it narrows the kind CHECK, so a followed mailbox can still be reverted.
func TestMigrate0190AddsMailFollowsAndReverts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, appURL := fresh0093Database(t, ctx, "aura_migrate0190_mail_follow")
	migrateToVersion(t, ctx, migrateURL, admin, 189)
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}
	var identityID string
	if err := admin.QueryRow(ctx, `SELECT id::text FROM aura.identities LIMIT 1`).Scan(&identityID); err != nil {
		t.Fatal(err)
	}
	sweep := insertTask(t, ctx, admin, identityID, "mail_follow", "active")
	if _, err := admin.Exec(ctx, `INSERT INTO aura.agent_job_runs (id, task_id, status, identity_id, task_kind, started_at, completed_at)
VALUES (gen_random_uuid(), $1, 'completed', $2, 'mail_follow', now(), now())`, sweep, identityID); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO aura.scheduler_tasks
(kind, schedule_kind, cron_expr, tz, payload, status, next_run_at, notify_route, identity_id)
VALUES ('mail_follow', 'cron', '0 * * * *', 'UTC', '{}', 'active', now(), 'stdout', $1)`, identityID); err == nil {
		t.Error("a second live sweep for one identity was accepted")
	}
	app, err := Open(ctx, &Config{URL: appURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	if _, err := app.Exec(ctx, `INSERT INTO aura.mail_follows
(identity_id, account, thread_id, anchor_id, counterpart, subject, anchor_at, line_at, deadline)
VALUES ($1, 'a', 't', 'm', 'c', 's', now(), now(), now())`, identityID); err == nil {
		t.Error("the app role wrote a follow-up with no identity set")
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down over a live sweep: %v", err)
	}
	if tableExists(t, ctx, admin, "mail_follows") {
		t.Error("the table survived the down")
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.scheduler_tasks WHERE kind = 'mail_follow'`); n != 0 {
		t.Errorf("%d sweeps survived the down", n)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.agent_job_runs WHERE task_kind = 'mail_follow'`); n != 0 {
		t.Errorf("%d sweep runs survived the down", n)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO aura.scheduler_tasks
(kind, schedule_kind, cron_expr, tz, payload, status, next_run_at, notify_route, identity_id)
VALUES ('mail_follow', 'cron', '0 * * * *', 'UTC', '{}', 'active', now(), 'stdout', $1)`, identityID); err == nil {
		t.Error("the narrowed CHECK accepts the kind")
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
