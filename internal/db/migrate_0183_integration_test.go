//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var pimWatchTables = []string{
	"pim_watch_settings", "pim_watch_labels", "pim_watch_cursors", "pim_watch_verdicts",
	"pim_watch_rules", "pim_watch_corrections", "pim_watch_accounts",
}

func tableExists(t *testing.T, ctx context.Context, admin *pgxpool.Pool, name string) bool {
	t.Helper()
	var found bool
	if err := admin.QueryRow(ctx, `SELECT to_regclass('aura.' || $1) IS NOT NULL`, name).Scan(&found); err != nil {
		t.Fatal(err)
	}
	return found
}

func insertTask(t *testing.T, ctx context.Context, admin *pgxpool.Pool, identityID, kind, status string) string {
	t.Helper()
	var id string
	err := admin.QueryRow(ctx, `INSERT INTO aura.scheduler_tasks
(id, kind, schedule_kind, cron_expr, tz, payload, status, paused_reason, next_run_at, notify_route, identity_id)
VALUES (gen_random_uuid(), $1, 'cron', '0 * * * *', 'UTC', $2::jsonb, $3, CASE WHEN $3 = 'paused' THEN 'operator' END, now(), 'stdout', $4) RETURNING id::text`,
		kind, `{"account_id":"`+kind+status+`"}`, status, identityID).Scan(&id)
	if err != nil {
		t.Fatalf("insert %s task: %v", kind, err)
	}
	return id
}

func insertRun(t *testing.T, ctx context.Context, admin *pgxpool.Pool, taskID string) {
	t.Helper()
	if _, err := admin.Exec(ctx, `INSERT INTO aura.agent_job_runs (id, task_id, status) VALUES (gen_random_uuid(), $1, 'completed')`, taskID); err != nil {
		t.Fatalf("insert run: %v", err)
	}
}

func count(t *testing.T, ctx context.Context, admin *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := admin.QueryRow(ctx, query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// The watch's tasks and runs go, the mail alerts' stay, and the kind CHECK refuses the two kinds.
func TestMigrate0183RemovesThePIMWatchAndLeavesTheMailAlerts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0183_remove")
	migrateToVersion(t, ctx, migrateURL, admin, 182)
	var identityID string
	if err := admin.QueryRow(ctx, `SELECT id::text FROM aura.identities LIMIT 1`).Scan(&identityID); err != nil {
		t.Fatal(err)
	}
	watch := insertTask(t, ctx, admin, identityID, "pim_watch", "active")
	digest := insertTask(t, ctx, admin, identityID, "pim_digest", "paused")
	alert := insertTask(t, ctx, admin, identityID, "mail_alert", "active")
	for _, id := range []string{watch, digest, alert, alert} {
		insertRun(t, ctx, admin, id)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO aura.pim_watch_labels (identity_id, name) VALUES ($1, 'work')`, identityID); err != nil {
		t.Fatal(err)
	}

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}

	for _, name := range pimWatchTables {
		if tableExists(t, ctx, admin, name) {
			t.Errorf("%s survived the migration", name)
		}
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM pg_indexes WHERE schemaname = 'aura'
AND indexname IN ('scheduler_tasks_one_pim_watch', 'scheduler_tasks_one_pim_digest')`); n != 0 {
		t.Errorf("%d one-live-task indexes survived", n)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.scheduler_tasks WHERE kind IN ('pim_watch', 'pim_digest')`); n != 0 {
		t.Errorf("%d watch tasks survived", n)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.agent_job_runs WHERE task_id IN ($1, $2)`, watch, digest); n != 0 {
		t.Errorf("%d watch runs survived", n)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.scheduler_tasks WHERE id = $1 AND status = 'active'`, alert); n != 1 {
		t.Errorf("the mail alert task is gone")
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.agent_job_runs WHERE task_id = $1`, alert); n != 2 {
		t.Errorf("the mail alert has %d runs, want its 2", n)
	}
	for _, kind := range []string{"pim_watch", "pim_digest"} {
		if _, err := admin.Exec(ctx, `INSERT INTO aura.scheduler_tasks
(kind, schedule_kind, cron_expr, tz, payload, status, next_run_at, notify_route, identity_id)
VALUES ($1, 'cron', '0 * * * *', 'UTC', '{}', 'active', now(), 'stdout', $2)`, kind, identityID); err == nil {
			t.Errorf("the kind CHECK admitted %s", kind)
		}
	}
}

// An install that never ran the watch has no such task, and the migration still goes through.
func TestMigrate0183WorksWithNoWatchTasks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0183_empty")
	migrateToVersion(t, ctx, migrateURL, admin, 182)
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}
	if tableExists(t, ctx, admin, "pim_watch_verdicts") {
		t.Fatal("the watch's tables survived")
	}
}

// The down brings the seven tables back empty, with their policies and grants and the kind CHECK,
// and the next up removes them again.
func TestMigrate0183DownThenUpRoundTrips(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, appURL := fresh0093Database(t, ctx, "aura_migrate0183_round")
	migrateToVersion(t, ctx, migrateURL, admin, 182)
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}
	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down: %v", err)
	}
	for _, name := range pimWatchTables {
		if !tableExists(t, ctx, admin, name) {
			t.Errorf("%s did not come back", name)
		}
		if n := count(t, ctx, admin, `SELECT count(*) FROM pg_policies WHERE schemaname = 'aura' AND tablename = $1`, name); n != 2 {
			t.Errorf("%s has %d policies, want its owner and require-identity pair", name, n)
		}
		if n := count(t, ctx, admin, `SELECT count(*) FROM pg_class WHERE oid = ('aura.' || $1)::regclass AND relrowsecurity`, name); n != 1 {
			t.Errorf("%s has no row-level security", name)
		}
	}
	var identityID string
	if err := admin.QueryRow(ctx, `SELECT id::text FROM aura.identities LIMIT 1`).Scan(&identityID); err != nil {
		t.Fatal(err)
	}
	insertTask(t, ctx, admin, identityID, "pim_watch", "active")
	insertTask(t, ctx, admin, identityID, "pim_digest", "active")
	// A second live watch of the same account is what the restored index refuses.
	if _, err := admin.Exec(ctx, `INSERT INTO aura.scheduler_tasks
(kind, schedule_kind, cron_expr, tz, payload, status, next_run_at, notify_route, identity_id)
VALUES ('pim_watch', 'cron', '0 * * * *', 'UTC', '{"account_id":"pim_watchactive"}', 'active', now(), 'stdout', $1)`, identityID); err == nil {
		t.Error("the one-live-watch index was not restored")
	}
	app, err := Open(ctx, &Config{URL: appURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	if n := count(t, ctx, app, `SELECT count(*) FROM aura.pim_watch_verdicts`); n != 0 {
		t.Errorf("the app role reads %d verdicts with no identity set, want RLS to show none", n)
	}

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again over watch tasks: %v", err)
	}
	if tableExists(t, ctx, admin, "pim_watch_settings") {
		t.Error("the tables survived the second up")
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.scheduler_tasks WHERE kind IN ('pim_watch', 'pim_digest')`); n != 0 {
		t.Errorf("%d watch tasks survived the second up", n)
	}
}
