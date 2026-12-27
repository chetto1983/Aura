//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"
)

// 0199 adds the proposals and the kind of the looks that make them, one live task per identity. Down
// takes the tasks before it narrows the kind CHECK.
func TestMigrate0199AddsProposalsAndReverts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, appURL := fresh0093Database(t, ctx, "aura_migrate0199_proposals")
	migrateToVersion(t, ctx, migrateURL, admin, 198)
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}
	var identityID string
	if err := admin.QueryRow(ctx, `SELECT id::text FROM aura.identities LIMIT 1`).Scan(&identityID); err != nil {
		t.Fatal(err)
	}
	task := insertTask(t, ctx, admin, identityID, "proposals", "active")
	if _, err := admin.Exec(ctx, `INSERT INTO aura.agent_job_runs (id, task_id, status, identity_id, task_kind, started_at, completed_at)
VALUES (gen_random_uuid(), $1, 'completed', $2, 'proposals', now(), now())`, task, identityID); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	const second = `INSERT INTO aura.scheduler_tasks
(kind, schedule_kind, cron_expr, tz, payload, status, next_run_at, notify_route, identity_id)
VALUES ('proposals', 'cron', '30 7,12,17 * * *', 'UTC', '{}', 'active', now(), 'none', $1)`
	if _, err := admin.Exec(ctx, second, identityID); err == nil {
		t.Error("a second live task for one identity was accepted")
	}
	app, err := Open(ctx, &Config{URL: appURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	if _, err := app.Exec(ctx, `INSERT INTO aura.proposals (identity_id, seen_at) VALUES ($1, now())`, identityID); err == nil {
		t.Error("the app role wrote a row with no identity set")
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down over a live task: %v", err)
	}
	if tableExists(t, ctx, admin, "proposals") {
		t.Error("the table survived the down")
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.scheduler_tasks WHERE kind = 'proposals'`); n != 0 {
		t.Errorf("%d tasks survived the down", n)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.agent_job_runs WHERE task_kind = 'proposals'`); n != 0 {
		t.Errorf("%d runs survived the down", n)
	}
	if _, err := admin.Exec(ctx, second, identityID); err == nil {
		t.Error("the narrowed CHECK accepts the kind")
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
