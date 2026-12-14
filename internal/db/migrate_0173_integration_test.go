//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Mail is Gofer's now (plan 2026-12-14, decision 16): the rows on the email route move first,
// then the three CHECKs drop it; the down migration admits it again and moves no row back.
func TestEmailRouteMigrationConvertsRows(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0173_email")
	migrateToVersion(t, ctx, migrateURL, admin, 172)
	var identityID string
	if err := admin.QueryRow(ctx, `SELECT id::text FROM aura.identities LIMIT 1`).Scan(&identityID); err != nil {
		t.Fatal(err)
	}
	seed := seedEmailRoutes(t, ctx, admin, identityID)

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct{ query, want string }{
		{`SELECT notify_route FROM aura.scheduler_tasks WHERE id = '` + seed.reminder + `'`, "stdout"},
		{`SELECT notify_route FROM aura.pending_notifications WHERE id = '` + seed.notification + `'`, "stdout"},
		{`SELECT default_notify FROM aura.identity_profiles WHERE identity_id = '` + identityID + `'`, ""},
		{`SELECT status || '/' || coalesce(paused_reason, '') FROM aura.scheduler_tasks WHERE id = '` + seed.mailActive + `'`, "cancelled/"},
		{`SELECT status || '/' || coalesce(paused_reason, '') FROM aura.scheduler_tasks WHERE id = '` + seed.mailPaused + `'`, "cancelled/"},
		{`SELECT status FROM aura.scheduler_tasks WHERE id = '` + seed.mailPending + `'`, "cancelled"},
		{`SELECT status FROM aura.message_drafts WHERE scheduled_task_id = '` + seed.mailActive + `'`, "declined"},
		{`SELECT status FROM aura.message_drafts WHERE scheduled_task_id = '` + seed.mailPending + `'`, "declined"},
		{`SELECT status FROM aura.scheduler_tasks WHERE id = '` + seed.mailSending + `'`, "cancelled"},
		// A claimed draft is sent, or is being: the migration leaves it as the cancel path does.
		{`SELECT status FROM aura.message_drafts WHERE scheduled_task_id = '` + seed.mailSending + `'`, "dispatching"},
		{`SELECT status FROM aura.scheduler_tasks WHERE id = '` + seed.whatsApp + `'`, "active"},
		{`SELECT status FROM aura.message_drafts WHERE scheduled_task_id = '` + seed.whatsApp + `'`, "approved"},
	} {
		var got string
		if err := admin.QueryRow(ctx, want.query).Scan(&got); err != nil || got != want.want {
			t.Errorf("%s = %q, %v; want %q", want.query, got, err, want.want)
		}
	}
	emailRefused := func(refused bool) {
		t.Helper()
		for _, setEmail := range []string{
			`UPDATE aura.scheduler_tasks SET notify_route = 'email' WHERE id = '` + seed.reminder + `'`,
			`UPDATE aura.pending_notifications SET notify_route = 'email' WHERE id = '` + seed.notification + `'`,
			`UPDATE aura.identity_profiles SET default_notify = 'email' WHERE identity_id = '` + identityID + `'`,
		} {
			if _, err := admin.Exec(ctx, setEmail); (err != nil) != refused {
				t.Errorf("%s: err = %v, want refused %v", setEmail, err, refused)
			}
		}
	}
	emailRefused(true)

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatal(err)
	}
	emailRefused(false)
	// A row on email after the down is converted by the next up, as on a first one.
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again over email rows: %v", err)
	}
	var route string
	if err := admin.QueryRow(ctx, `SELECT notify_route FROM aura.scheduler_tasks WHERE id = $1`, seed.reminder).Scan(&route); err != nil || route != "stdout" {
		t.Fatalf("up again: notify_route %q, %v", route, err)
	}
	emailRefused(true)
}

type emailRouteSeed struct {
	reminder, notification, mailActive, mailPaused, mailPending, mailSending, whatsApp string
}

func seedEmailRoutes(t *testing.T, ctx context.Context, admin *pgxpool.Pool, identityID string) emailRouteSeed {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	task := func(kind, status, route, payload string) string {
		t.Helper()
		id := uuid.NewString()
		var reason any
		if status == "paused" {
			reason = "operator"
		}
		exec(`INSERT INTO aura.scheduler_tasks (id, kind, schedule_kind, status, paused_reason, notify_route, payload, identity_id)
VALUES ($1, $2, 'at', $3, $4, $5, $6::jsonb, $7)`, id, kind, status, reason, route, payload, identityID)
		return id
	}
	// A pending draft has no reviewed arguments yet; an approved or dispatching one has them, and a
	// dispatching one its claim time (0134, 0155).
	draft := func(taskID, call, status string) {
		t.Helper()
		sendAt := time.Now().Add(time.Hour)
		exec(`INSERT INTO aura.message_drafts
(identity_id, conversation_id, tool_call_id, recipe, tool_name, registered_tool_name, action,
 original_args, original_fingerprint, expires_at, scheduled_task_id, send_at, status,
 effective_args, effective_fingerprint, dispatch_started_at)
VALUES ($1, 'c', $2, 'recipe:whatsapp', 'send_message', 'wa__send_message', '', '{}', repeat('a', 64),
 $3, $4, $5, $6::text,
 CASE WHEN $6::text = 'pending' THEN NULL ELSE '{}'::jsonb END,
 CASE WHEN $6::text = 'pending' THEN NULL ELSE repeat('b', 64) END,
 CASE WHEN $6::text = 'dispatching' THEN now() END)`, identityID, call, sendAt.Add(15*time.Minute), taskID, sendAt, status)
	}
	const mail = `{"channel":"email","account":"acc-1","to":["someone@example.com"],"subject":"Hi","text":"Ciao"}`
	s := emailRouteSeed{
		reminder:    task("reminder", "active", "email", `{"text":"report"}`),
		mailActive:  task("message", "active", "none", mail),
		mailPaused:  task("message", "paused", "none", mail),
		mailPending: task("message", "pending_approval", "none", mail),
		mailSending: task("message", "active", "none", mail),
		whatsApp:    task("message", "active", "none", `{"channel":"whatsapp","recipient":"10000000000","text":"Ciao"}`),
	}
	draft(s.mailActive, "d-mail", "approved")
	draft(s.mailPending, "d-mail-pending", "pending")
	draft(s.mailSending, "d-mail-sending", "dispatching")
	draft(s.whatsApp, "d-whatsapp", "approved")
	run := uuid.NewString()
	exec(`INSERT INTO aura.agent_job_runs (id, task_id, status) VALUES ($1, $2, 'failed')`, run, s.reminder)
	s.notification = uuid.NewString()
	exec(`INSERT INTO aura.pending_notifications (id, run_id, notify_route, identity_id, body, notify_after)
VALUES ($1, $2, 'email', $3, 'report', now())`, s.notification, run, identityID)
	exec(`INSERT INTO aura.identity_profiles (identity_id, display_name, default_notify) VALUES ($1, 'A', 'email')`, identityID)
	return s
}
