//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// 0164 adds aura.conversation_turns.interrupted_reason: NULL for every existing turn, and only a
// code from the bounded vocabulary is accepted.
func TestMigration0164LeavesExistingTurnsUnmarkedAndBoundsTheCode(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0164_interrupted_turns")
	migrateToVersion(t, ctx, migrateURL, admin, 163)
	convID := uuid.New()
	if _, err := admin.Exec(ctx, "INSERT INTO aura.conversations (id, identity_id) VALUES ($1, $2)", convID, seededOperatorIdentity); err != nil {
		t.Fatalf("seed conversation: %v", err)
	}
	if _, err := admin.Exec(ctx, "INSERT INTO aura.conversation_turns (conversation_id, seq, role, content) VALUES ($1, 1, 'assistant', '[run interrupted before it produced an answer: the run was stopped; the question above is unanswered — send it again to retry]')", convID); err != nil {
		t.Fatalf("seed turn: %v", err)
	}
	if _, err := admin.Exec(ctx, "SELECT interrupted_reason FROM aura.conversation_turns"); err == nil {
		t.Fatal("before 0164 aura.conversation_turns already had interrupted_reason")
	}

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0164 up: %v", err)
	}
	var reason *string
	if err := admin.QueryRow(ctx, "SELECT interrupted_reason FROM aura.conversation_turns WHERE conversation_id = $1", convID).Scan(&reason); err != nil || reason != nil {
		t.Fatalf("an existing turn's interrupted_reason = %v, %v; want NULL, its text is never read", reason, err)
	}
	for _, code := range []string{"stopped", "timeout", "unavailable", "permission", "invalid", "internal"} {
		if _, err := admin.Exec(ctx, "UPDATE aura.conversation_turns SET interrupted_reason = $2 WHERE conversation_id = $1", convID, code); err != nil {
			t.Fatalf("code %q rejected: %v", code, err)
		}
	}
	if _, err := admin.Exec(ctx, "UPDATE aura.conversation_turns SET interrupted_reason = 'the run was stopped' WHERE conversation_id = $1", convID); err == nil {
		t.Fatal("the column accepted a phrase; it holds a bounded code")
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("migrate 0164 down: %v", err)
	}
	if _, err := admin.Exec(ctx, "SELECT interrupted_reason FROM aura.conversation_turns"); err == nil {
		t.Fatal("after 0164 down the column is still there")
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0164 up again: %v", err)
	}
}
