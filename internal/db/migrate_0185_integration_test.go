//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// migrateBelow0185 leaves the database one step under 0185, whatever number the migration before it
// landed with.
func migrateBelow0185(t *testing.T, ctx context.Context, migrateURL string, admin *pgxpool.Pool) {
	t.Helper()
	if _, err := Migrate(ctx, migrateURL); err != nil {
		t.Fatalf("migrate fresh database to head: %v", err)
	}
	above, err := MigrationStepsAbove(185)
	if err != nil {
		t.Fatalf("count embedded migrations above 185: %v", err)
	}
	if err := MigrateSteps(ctx, migrateURL, -(above + 1)); err != nil {
		t.Fatalf("step down under 185: %v", err)
	}
	if got := currentMigrationVersion(t, ctx, admin); got >= 185 {
		t.Fatalf("version = %d, want one under 185", got)
	}
}

func seed0185(t *testing.T, ctx context.Context, admin *pgxpool.Pool, identityID string) {
	t.Helper()
	exec := func(stmt string, args ...any) {
		if _, err := admin.Exec(ctx, stmt, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	exec(`INSERT INTO aura.mcp_server (name, source) VALUES ('calendar', 'recipe:calendar'), ('work-pim', 'recipe:calendar'), ('mail', 'recipe:mail')`)
	exec(`INSERT INTO aura.identity_mcp_oauth (identity_id, server_name, resource_url, access_token_enc)
VALUES ($1, 'calendar', 'http://aura-pim-mcp:8080/', '\x00'), ($1, 'mail', 'http://aura-gofer:8090/mcp', '\x00')`, identityID)
	// calendarly__ is the decoy a LIKE 'calendar__%' would take: _ matches any character.
	exec(`INSERT INTO aura.gateway_approval_grants (identity_id, tool) VALUES
($1, 'calendar__send_email'), ($1, 'calendar__delete_event'), ($1, 'mail__send_message'), ($1, 'calendarly__x')`, identityID)
	exec(`INSERT INTO aura.gateway_tool_policies (identity_id, tool, policy) VALUES
($1, 'calendar__send_email', 'deny'), ($1, 'mail__send_message', 'ask'), ($1, 'calendarly__x', 'deny')`, identityID)
	exec(`INSERT INTO aura.message_drafts
(identity_id, conversation_id, tool_call_id, recipe, tool_name, registered_tool_name, action, original_args, original_fingerprint, expires_at)
VALUES ($1, 'c', 'call-email', 'recipe:calendar', 'send_email', 'calendar__send_email', '', '{}', repeat('a', 64), now() + interval '1 hour')`, identityID)
}

// The calendar recipe's registry rows, OAuth grants, approvals and policies go; Gofer's mail and
// a name that only looks like calendar's stay, and so does the drafts' history.
func TestMigrate0185RemovesTheCalendarRecipeAndLeavesTheMailRecipe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0185_remove")
	migrateBelow0185(t, ctx, migrateURL, admin)
	var identityID string
	if err := admin.QueryRow(ctx, `SELECT id::text FROM aura.identities LIMIT 1`).Scan(&identityID); err != nil {
		t.Fatal(err)
	}
	seed0185(t, ctx, admin, identityID)

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}

	for _, check := range []struct {
		what, query string
		want        int
	}{
		{"calendar registry rows", `SELECT count(*) FROM aura.mcp_server WHERE source = 'recipe:calendar'`, 0},
		{"the mail registry row", `SELECT count(*) FROM aura.mcp_server WHERE name = 'mail' AND source = 'recipe:mail'`, 1},
		{"calendar OAuth grants", `SELECT count(*) FROM aura.identity_mcp_oauth WHERE server_name = 'calendar'`, 0},
		{"the mail OAuth grant", `SELECT count(*) FROM aura.identity_mcp_oauth WHERE server_name = 'mail'`, 1},
		{"calendar__ approvals", `SELECT count(*) FROM aura.gateway_approval_grants WHERE starts_with(tool, 'calendar__')`, 0},
		{"the other approvals", `SELECT count(*) FROM aura.gateway_approval_grants WHERE tool IN ('mail__send_message', 'calendarly__x')`, 2},
		{"calendar__ policies", `SELECT count(*) FROM aura.gateway_tool_policies WHERE starts_with(tool, 'calendar__')`, 0},
		{"the other policies", `SELECT count(*) FROM aura.gateway_tool_policies WHERE tool IN ('mail__send_message', 'calendarly__x')`, 2},
		{"the email draft's history", `SELECT count(*) FROM aura.message_drafts WHERE recipe = 'recipe:calendar'`, 1},
	} {
		if got := count(t, ctx, admin, check.query); got != check.want {
			t.Errorf("%s: %d rows, want %d", check.what, got, check.want)
		}
	}
}

// An install that never had the calendar recipe has nothing to delete, and the migration and its
// no-op down still go through.
func TestMigrate0185WorksWhereTheCalendarRecipeNeverWas(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0185_empty")
	migrateBelow0185(t, ctx, migrateURL, admin)
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}
	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.mcp_server`); n != 0 {
		t.Errorf("%d registry rows appeared", n)
	}
}
