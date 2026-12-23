//go:build db_integration

package db

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// 0195 tells a call that is not a message (NULL) from a message with nothing to edit (empty). A card
// parked before it is NULL and stays pending both ways.
func TestMigrate0195AddsApprovalEditsAndReverts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0195_approval_edits")
	migrateToVersion(t, ctx, migrateURL, admin, 194)
	convID := uuid.New()
	if _, err := admin.Exec(ctx, "INSERT INTO aura.conversations (id, identity_id) VALUES ($1, $2)", convID, seededOperatorIdentity); err != nil {
		t.Fatalf("seed conversation: %v", err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO aura.tool_approvals
(identity_id, conversation_id, pause_token, assistant_seq, call_index, tool_call_id, tool_name, source, execute_args, execute_fingerprint)
VALUES ($1, $2, gen_random_uuid(), 1, 0, 'old', 'mail__send_message', 'gateway', '{"subject":"x"}', repeat('a', 64))`,
		seededOperatorIdentity, convID); err != nil {
		t.Fatalf("seed a card parked before 0195: %v", err)
	}
	assert0195Columns(t, ctx, admin, 0)

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0195 up: %v", err)
	}
	assert0195Columns(t, ctx, admin, 2)
	assert0195Row(t, ctx, admin, nil, map[string]string{})
	for _, fields := range [][]string{{}, {"subject", "body"}, nil} {
		if _, err := admin.Exec(ctx, "UPDATE aura.tool_approvals SET message_fields = $1", fields); err != nil {
			t.Fatalf("store fields %#v: %v", fields, err)
		}
		assert0195Row(t, ctx, admin, fields, map[string]string{})
	}
	edits := map[string]string{"subject": "Più \"tardi\"\n\\ ok \u200b"}
	raw, err := json.Marshal(edits)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "UPDATE aura.tool_approvals SET message_fields = '{subject}', operator_edits = $1", raw); err != nil {
		t.Fatalf("store an edit: %v", err)
	}
	assert0195Row(t, ctx, admin, []string{"subject"}, edits)
	for _, bad := range []string{`'[]'`, `'"text"'`, `NULL`} {
		if _, err := admin.Exec(ctx, "UPDATE aura.tool_approvals SET operator_edits = "+bad); err == nil {
			t.Errorf("operator_edits takes %s", bad)
		}
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("migrate 0195 down over an edited card: %v", err)
	}
	assert0195Columns(t, ctx, admin, 0)
	var pending int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM aura.tool_approvals WHERE status = 'pending'").Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("pending cards after the down = %d, %v; want the one that waited", pending, err)
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0195 up again: %v", err)
	}
	assert0195Row(t, ctx, admin, nil, map[string]string{})
}

func assert0195Columns(t *testing.T, ctx context.Context, admin *pgxpool.Pool, want int) {
	t.Helper()
	var got int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
WHERE table_schema = 'aura' AND table_name = 'tool_approvals' AND column_name IN ('message_fields', 'operator_edits')`).Scan(&got); err != nil || got != want {
		t.Fatalf("0195 columns = %d, %v; want %d", got, err, want)
	}
}

// assert0195Row compares nil and empty as different, which is what the column is for.
func assert0195Row(t *testing.T, ctx context.Context, admin *pgxpool.Pool, fields []string, edits map[string]string) {
	t.Helper()
	var gotFields []string
	var raw []byte
	if err := admin.QueryRow(ctx, "SELECT message_fields, operator_edits FROM aura.tool_approvals").Scan(&gotFields, &raw); err != nil {
		t.Fatalf("read the card: %v", err)
	}
	var gotEdits map[string]string
	if err := json.Unmarshal(raw, &gotEdits); err != nil {
		t.Fatalf("operator_edits %s: %v", raw, err)
	}
	if !reflect.DeepEqual(gotFields, fields) || !reflect.DeepEqual(gotEdits, edits) {
		t.Fatalf("card = %#v, %#v; want %#v, %#v", gotFields, gotEdits, fields, edits)
	}
}
