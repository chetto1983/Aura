//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// 0207 adds the code of an account with no credit. Going back, such a turn reads as a rejected request.
func TestMigration0207LetsARoundEndForWantOfCredit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0207_interrupted_credit")
	migrateToVersion(t, ctx, migrateURL, admin, 206)
	convID := uuid.New()
	if _, err := admin.Exec(ctx, "INSERT INTO aura.conversations (id, identity_id) VALUES ($1, $2)", convID, seededOperatorIdentity); err != nil {
		t.Fatalf("seed conversation: %v", err)
	}
	if _, err := admin.Exec(ctx, "INSERT INTO aura.conversation_turns (conversation_id, seq, role, content) VALUES ($1, 1, 'assistant', 'x')", convID); err != nil {
		t.Fatalf("seed turn: %v", err)
	}
	const noCredit = "UPDATE aura.conversation_turns SET interrupted_reason = 'credit' WHERE conversation_id = $1"
	if _, err := admin.Exec(ctx, noCredit, convID); err == nil {
		t.Fatal("before 0207 the code was accepted")
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0207 up: %v", err)
	}
	if _, err := admin.Exec(ctx, noCredit, convID); err != nil {
		t.Fatalf("after 0207 the code is refused: %v", err)
	}
	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("migrate 0207 down: %v", err)
	}
	var reason string
	if err := admin.QueryRow(ctx, "SELECT interrupted_reason FROM aura.conversation_turns WHERE conversation_id = $1", convID).Scan(&reason); err != nil || reason != "invalid" {
		t.Fatalf("reason after the way back = %q, %v; want invalid", reason, err)
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0207 up again: %v", err)
	}
}
