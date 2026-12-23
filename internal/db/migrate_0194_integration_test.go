//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// 0194 admits a stopped call's end row. Down keeps the row, as the error such a call was before,
// and leaves the ledger append-only.
func TestMigrate0194AdmitsCanceledCallsAndReverts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0194_canceled_calls")
	migrateToVersion(t, ctx, migrateURL, admin, 193)
	convID := uuid.New()
	if _, err := admin.Exec(ctx, "INSERT INTO aura.conversations (id, identity_id) VALUES ($1, $2)", convID, seededOperatorIdentity); err != nil {
		t.Fatalf("seed conversation: %v", err)
	}
	end := func(call, status string) error {
		_, err := admin.Exec(ctx, `INSERT INTO aura.tool_invocations
(conversation_id, request_id, tool_call_id, tool_name, event_kind, seq, ts, ended_at, status)
VALUES ($1, $1, $2, 'shell_exec', 'end', 1, now(), now(), $3)`, convID, call, status)
		return err
	}
	if err := end("done", "ok"); err != nil {
		t.Fatalf("seed a finished call: %v", err)
	}
	if end("early", "canceled") == nil {
		t.Fatal("before 0194 the ledger already took a canceled call")
	}

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0194 up: %v", err)
	}
	if err := end("stopped", "canceled"); err != nil {
		t.Fatalf("after 0194 a canceled call is refused: %v", err)
	}
	if end("odd", "stopped") == nil {
		t.Fatal("after 0194 the ledger takes any status")
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("migrate 0194 down over a canceled call: %v", err)
	}
	var status, errText string
	if err := admin.QueryRow(ctx, `SELECT status, error FROM aura.tool_invocations
WHERE conversation_id = $1 AND tool_call_id = 'stopped'`, convID).Scan(&status, &errText); err != nil || status != "error" || errText != "context canceled" {
		t.Fatalf("a canceled call after the down = %q, %q, %v; want an error that says why", status, errText, err)
	}
	if end("late", "canceled") == nil {
		t.Error("the narrowed CHECK accepts a canceled call")
	}
	if _, err := admin.Exec(ctx, "UPDATE aura.tool_invocations SET status = 'ok' WHERE conversation_id = $1", convID); err == nil {
		t.Error("the down left the ledger open to UPDATE")
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0194 up again: %v", err)
	}
}
