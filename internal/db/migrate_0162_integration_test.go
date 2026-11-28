//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// 0162 adds aura.conversations.unpriced_turns, the count of assistant turns its
// total_cost_usd leaves out, starting at 0 for every existing conversation.
func TestMigration0162CountsAConversationsUnpricedTurns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0162_unpriced_turns")
	migrateToVersion(t, ctx, migrateURL, admin, 161)
	convID := uuid.New()
	if _, err := admin.Exec(ctx, "INSERT INTO aura.conversations (id, identity_id) VALUES ($1, $2)", convID, seededOperatorIdentity); err != nil {
		t.Fatalf("seed conversation: %v", err)
	}
	if _, err := admin.Exec(ctx, "SELECT unpriced_turns FROM aura.conversations"); err == nil {
		t.Fatal("before 0162 aura.conversations already had unpriced_turns")
	}

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0162 up: %v", err)
	}
	var unpriced int
	if err := admin.QueryRow(ctx, "SELECT unpriced_turns FROM aura.conversations WHERE id = $1", convID).Scan(&unpriced); err != nil || unpriced != 0 {
		t.Fatalf("an existing conversation's unpriced_turns = %d, %v; want 0", unpriced, err)
	}
	if _, err := admin.Exec(ctx, "UPDATE aura.conversations SET unpriced_turns = unpriced_turns + 1 WHERE id = $1", convID); err != nil {
		t.Fatalf("count an unpriced turn: %v", err)
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("migrate 0162 down: %v", err)
	}
	if _, err := admin.Exec(ctx, "SELECT unpriced_turns FROM aura.conversations"); err == nil {
		t.Fatal("after 0162 down the column is still there")
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("migrate 0162 up again: %v", err)
	}
}
