//go:build db_integration

package db

import (
	"context"
	"io/fs"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var mailAlertTables = []string{"mail_alert_ledger", "mail_alert_settings"}

// beforeMailAlertRemoval is a database whose next migration is the one that removes the alerts,
// found by its name: its number is given at landing.
func beforeMailAlertRemoval(t *testing.T, ctx context.Context, name string) (admin *pgxpool.Pool, migrateURL, appURL string) {
	t.Helper()
	files, err := fs.Glob(migrationsFS, "migrations/*_remove_mail_alerts.up.sql")
	if err != nil || len(files) != 1 {
		t.Fatalf("the removal's migration: %v, %v", files, err)
	}
	number, _, _ := strings.Cut(strings.TrimPrefix(files[0], "migrations/"), "_")
	version, err := strconv.Atoi(number)
	if err != nil {
		t.Fatal(err)
	}
	admin, migrateURL, appURL = fresh0093Database(t, ctx, name)
	migrateToVersion(t, ctx, migrateURL, admin, version-1)
	return admin, migrateURL, appURL
}

func mustExec(t *testing.T, ctx context.Context, admin *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := admin.Exec(ctx, query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// toldRun is an ended run of a task, written in its conversation, with a notice held for the quiet
// hours and its buttons, and a push still to be sent.
func toldRun(t *testing.T, ctx context.Context, admin *pgxpool.Pool, identityID, taskID, kind string) {
	t.Helper()
	var run string
	if err := admin.QueryRow(ctx, `INSERT INTO aura.agent_job_runs (id, task_id, status, identity_id, task_kind, started_at, completed_at)
VALUES (gen_random_uuid(), $1, 'completed', $2, $3, now(), now()) RETURNING id::text`, taskID, identityID, kind).Scan(&run); err != nil {
		t.Fatalf("seed a %s run: %v", kind, err)
	}
	mustExec(t, ctx, admin, `INSERT INTO aura.pending_notifications (id, run_id, notify_route, body, notify_after, identity_id, telegram_user_id, buttons)
VALUES (gen_random_uuid(), $1, 'telegram', $2, now() + interval '8 hours', $3, 42, '[{"text":"Sì","data":"x|1|y"}]')`, run, "held "+kind, identityID)
	mustExec(t, ctx, admin, `INSERT INTO aura.push_notices (identity_id, kind, ref, due_at, expires_at)
VALUES ($1, 'run', $2, now(), now() + interval '1 day')`, identityID, run)
}

func TestMigrationRemovesTheMailAlertsAndTheirNoticesOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, _ := beforeMailAlertRemoval(t, ctx, "aura_remove_mail_alerts")
	var person, other, conversation string
	if err := admin.QueryRow(ctx, `SELECT id::text FROM aura.identities LIMIT 1`).Scan(&person); err != nil {
		t.Fatal(err)
	}
	if err := admin.QueryRow(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES (gen_random_uuid(), 'paused person', 'user') RETURNING id::text`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if err := admin.QueryRow(ctx, `INSERT INTO aura.conversations (id, identity_id, title) VALUES (gen_random_uuid(), $1, 'Posta importante') RETURNING id::text`, person).Scan(&conversation); err != nil {
		t.Fatal(err)
	}

	alert := insertTask(t, ctx, admin, person, "mail_alert", "active")
	mustExec(t, ctx, admin, `UPDATE aura.scheduler_tasks SET origin_conversation_id = $2 WHERE id = $1`, alert, conversation)
	paused := insertTask(t, ctx, admin, other, "mail_alert", "paused")
	const deleted = "00000000-0000-4000-8000-00000000dead"
	toldRun(t, ctx, admin, person, alert, "mail_alert")
	toldRun(t, ctx, admin, other, paused, "mail_alert")
	toldRun(t, ctx, admin, person, deleted, "mail_alert")
	mustExec(t, ctx, admin, `INSERT INTO aura.agent_job_runs (id, task_id, status, identity_id, task_kind)
VALUES (gen_random_uuid(), $1, 'running', $2, 'mail_alert')`, alert, person)
	mustExec(t, ctx, admin, `INSERT INTO aura.mail_alert_ledger (identity_id, account, message_id, received_at, verdict)
VALUES ($1, 'gmail', 'm1', now(), 'alerted')`, person)
	mustExec(t, ctx, admin, `INSERT INTO aura.mail_alert_settings (identity_id, sentence, failing_since, failing_cause)
VALUES ($1, 'clienti', now(), 'mail')`, person)

	kept := map[string]string{}
	for _, kind := range []string{"mail_follow", "reminder"} {
		kept[kind] = insertTask(t, ctx, admin, person, kind, "active")
		toldRun(t, ctx, admin, person, kept[kind], kind)
	}
	mustExec(t, ctx, admin, `INSERT INTO aura.mail_follows (identity_id, account, thread_id, anchor_id, counterpart, subject, anchor_at, line_at, deadline)
VALUES ($1, 'gmail', 't1', 'a1', 'ada@example.com', 'Offerta', now(), now(), now())`, person)

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}

	for _, name := range mailAlertTables {
		if tableExists(t, ctx, admin, name) {
			t.Errorf("%s survived the migration", name)
		}
	}
	for what, query := range map[string]string{
		"tasks":        `SELECT count(*) FROM aura.scheduler_tasks WHERE kind = 'mail_alert'`,
		"runs":         `SELECT count(*) FROM aura.agent_job_runs WHERE task_kind = 'mail_alert'`,
		"held notices": `SELECT count(*) FROM aura.pending_notifications WHERE body = 'held mail_alert'`,
		"pushes":       `SELECT count(*) FROM aura.push_notices p WHERE p.kind = 'run' AND NOT EXISTS (SELECT 1 FROM aura.agent_job_runs r WHERE r.id = p.ref)`,
		"indexes":      `SELECT count(*) FROM pg_indexes WHERE schemaname = 'aura' AND indexname LIKE '%mail_alert%'`,
	} {
		if n := count(t, ctx, admin, query); n != 0 {
			t.Errorf("%d %s of the alerts survived", n, what)
		}
	}
	for kind, id := range kept {
		if n := count(t, ctx, admin, `SELECT count(*) FROM aura.scheduler_tasks t
JOIN aura.agent_job_runs r ON r.task_id = t.id
JOIN aura.pending_notifications n ON n.run_id = r.id AND n.status = 'pending' AND jsonb_array_length(n.buttons) = 1
JOIN aura.push_notices p ON p.ref = r.id
WHERE t.id = $1 AND t.status = 'active'`, id); n != 1 {
			t.Errorf("the %s lost its task, its run, its held notice or its push", kind)
		}
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.mail_follows WHERE identity_id = $1`, person); n != 1 {
		t.Error("the followed mail is gone")
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.conversations WHERE id = $1`, conversation); n != 1 {
		t.Error("the person's conversation is gone")
	}
	if _, err := admin.Exec(ctx, `INSERT INTO aura.scheduler_tasks
(id, kind, schedule_kind, every_minutes, tz, payload, status, next_run_at, notify_route, identity_id)
VALUES (gen_random_uuid(), 'mail_alert', 'every', 5, 'UTC', '{}', 'active', now(), 'stdout', $1)`, person); err == nil ||
		!strings.Contains(err.Error(), "scheduler_tasks_kind_check") {
		t.Errorf("a mail_alert task was answered %v, want the kind CHECK to refuse it", err)
	}
}

// An install whose people never turned the alerts on goes through too.
func TestMigrationRemovesNothingWhereTheAlertsNeverRan(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, _ := beforeMailAlertRemoval(t, ctx, "aura_remove_mail_alerts_empty")
	before := count(t, ctx, admin, `SELECT count(*) FROM aura.scheduler_tasks`)
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}
	if after := count(t, ctx, admin, `SELECT count(*) FROM aura.scheduler_tasks`); after != before {
		t.Errorf("%d tasks before, %d after", before, after)
	}
}

// columnsOf is a table as the catalogue describes it: columns, constraints, indexes, policies, grants.
func columnsOf(t *testing.T, ctx context.Context, admin *pgxpool.Pool, table string) string {
	t.Helper()
	var shape string
	if err := admin.QueryRow(ctx, `SELECT concat_ws(E'\n',
(SELECT string_agg(concat_ws(' ', column_name, data_type, is_nullable, column_default, identity_generation), E'\n' ORDER BY ordinal_position)
   FROM information_schema.columns WHERE table_schema = 'aura' AND table_name = $1),
(SELECT string_agg(conname || ' ' || pg_get_constraintdef(oid), E'\n' ORDER BY conname)
   FROM pg_constraint WHERE conrelid = ('aura.' || $1)::regclass),
(SELECT string_agg(indexdef, E'\n' ORDER BY indexname) FROM pg_indexes WHERE schemaname = 'aura' AND tablename = $1),
(SELECT string_agg(concat_ws(' ', policyname, permissive, roles::text, cmd, qual, with_check), E'\n' ORDER BY policyname)
   FROM pg_policies WHERE schemaname = 'aura' AND tablename = $1),
(SELECT string_agg(grantee || ' ' || privilege_type, E'\n' ORDER BY grantee, privilege_type)
   FROM information_schema.role_table_grants WHERE table_schema = 'aura' AND table_name = $1),
(SELECT 'rls ' || relrowsecurity FROM pg_class WHERE oid = ('aura.' || $1)::regclass))`, table).Scan(&shape); err != nil {
		t.Fatal(err)
	}
	return shape
}

// The down brings the two tables back empty, exactly as they were, with the kind and its index; the
// next up removes them again, over a task made in between, and the downs under it still run.
func TestTheMailAlertRemovalGoesDownAndUpAgain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, _ := beforeMailAlertRemoval(t, ctx, "aura_remove_mail_alerts_round")
	want := map[string]string{}
	for _, name := range mailAlertTables {
		want[name] = columnsOf(t, ctx, admin, name)
	}
	for _, steps := range []int{1, -1} {
		if err := MigrateSteps(ctx, migrateURL, steps); err != nil {
			t.Fatalf("%d step: %v", steps, err)
		}
	}
	for _, name := range mailAlertTables {
		if got := columnsOf(t, ctx, admin, name); got != want[name] {
			t.Errorf("%s came back as\n%s\nwant\n%s", name, got, want[name])
		}
	}
	var person string
	if err := admin.QueryRow(ctx, `SELECT id::text FROM aura.identities LIMIT 1`).Scan(&person); err != nil {
		t.Fatal(err)
	}
	insertTask(t, ctx, admin, person, "mail_alert", "active")
	if _, err := admin.Exec(ctx, `INSERT INTO aura.scheduler_tasks
(id, kind, schedule_kind, every_minutes, tz, payload, status, next_run_at, notify_route, identity_id)
VALUES (gen_random_uuid(), 'mail_alert', 'every', 5, 'UTC', '{}', 'active', now(), 'stdout', $1)`, person); err == nil {
		t.Error("the one-live-task index did not come back")
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again over a task: %v", err)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.scheduler_tasks WHERE kind = 'mail_alert'`); n != 0 || tableExists(t, ctx, admin, "mail_alert_ledger") {
		t.Errorf("%d tasks, or a table, survived the second up", n)
	}
	migrateToVersion(t, ctx, migrateURL, admin, 174)
	if _, err := Migrate(ctx, migrateURL); err != nil {
		t.Fatalf("from before the alerts to the head: %v", err)
	}
}
