//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// 0163 adds aura.conversation_turns.held, false for every existing turn.
func TestMigration0163MarksNoExistingTurnHeld(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0163_held_turns")
	migrateToVersion(t, ctx, migrateURL, admin, 162)
	convID := uuid.New()
	if _, err := admin.Exec(ctx, "INSERT INTO aura.conversations (id, identity_id) VALUES ($1, $2)", convID, seededOperatorIdentity); err != nil {
		t.Fatalf("seed conversation: %v", err)
	}
	if _, err := admin.Exec(ctx, "INSERT INTO aura.conversation_turns (conversation_id, seq, role, content) VALUES ($1, 1, 'user', 'hi')", convID); err != nil {
		t.Fatalf("seed turn: %v", err)
	}
	if _, err := admin.Exec(ctx, "SELECT held FROM aura.conversation_turns"); err == nil {
		t.Fatal("before 0163 aura.conversation_turns already had held")
	}

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0163 up: %v", err)
	}
	var held bool
	if err := admin.QueryRow(ctx, "SELECT held FROM aura.conversation_turns WHERE conversation_id = $1", convID).Scan(&held); err != nil || held {
		t.Fatalf("an existing turn's held = %v, %v; want false", held, err)
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("migrate 0163 down: %v", err)
	}
	if _, err := admin.Exec(ctx, "SELECT held FROM aura.conversation_turns"); err == nil {
		t.Fatal("after 0163 down the column is still there")
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0163 up again: %v", err)
	}
}
