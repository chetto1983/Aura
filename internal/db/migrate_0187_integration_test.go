//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"
)

// A scheduled task's consents to the retired calendar__ tools go; its mail__ consent and a tool
// that only looks like calendar's stay.
func TestMigrate0187RemovesTheCalendarConsentsAndKeepsTheOthers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0187_consents")
	migrateToVersion(t, ctx, migrateURL, admin, 186)
	var identityID string
	if err := admin.QueryRow(ctx, `SELECT id::text FROM aura.identities LIMIT 1`).Scan(&identityID); err != nil {
		t.Fatal(err)
	}
	var taskID string
	if err := admin.QueryRow(ctx, `INSERT INTO aura.scheduler_tasks
(id, kind, schedule_kind, every_minutes, tz, payload, status, next_run_at, notify_route, identity_id)
VALUES (gen_random_uuid(), 'agent_job', 'every', 60, 'UTC', '{"goal":"[aura-misura] 0187"}'::jsonb, 'active', now(), 'none', $1)
RETURNING id::text`, identityID).Scan(&taskID); err != nil {
		t.Fatalf("seed task: %v", err)
	}
	// calendarly__ is the decoy a LIKE 'calendar__%' would take: _ matches any character.
	if _, err := admin.Exec(ctx, `INSERT INTO aura.scheduler_task_consents (task_id, identity_id, tool, action) VALUES
($1, $2::uuid, 'calendar__send_email', ''), ($1, $2::uuid, 'calendar__calendar', 'create_event'),
($1, $2::uuid, 'mail__send_message', ''), ($1, $2::uuid, 'calendarly__x', '')`, taskID, identityID); err != nil {
		t.Fatalf("seed consents: %v", err)
	}

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}

	for _, check := range []struct {
		what, query string
		want        int
	}{
		{"calendar__ consents", `SELECT count(*) FROM aura.scheduler_task_consents WHERE starts_with(tool, 'calendar__')`, 0},
		{"the mail__ consent", `SELECT count(*) FROM aura.scheduler_task_consents WHERE tool = 'mail__send_message'`, 1},
		{"the look-alike consent", `SELECT count(*) FROM aura.scheduler_task_consents WHERE tool = 'calendarly__x'`, 1},
	} {
		if got := count(t, ctx, admin, check.query); got != check.want {
			t.Errorf("%s: %d rows, want %d", check.what, got, check.want)
		}
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := count(t, ctx, admin, `SELECT count(*) FROM aura.scheduler_task_consents`); got != 2 {
		t.Errorf("after down: %d consents, want the 2 the migration kept", got)
	}
}
