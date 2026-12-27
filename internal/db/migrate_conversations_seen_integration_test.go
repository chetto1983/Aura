//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// On the day of the update no chat has a dot: whatever anybody's chats held counts as seen, though the
// migration runs with no identity and the table is closed without one.
func TestMigrateEveryChatStartsAsSeen(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	version := versionOf(t, "conversations_seen")
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate_conversations_seen")
	migrateToVersion(t, ctx, migrateURL, admin, version-1)

	want := map[string]int{}
	for _, turns := range []int{0, 1, 3} {
		person, chat := uuid.NewString(), uuid.NewString()
		if _, err := admin.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user')`, person, "p-"+person); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(ctx, `INSERT INTO aura.conversations (id, identity_id) VALUES ($1, $2)`, chat, person); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(ctx, `INSERT INTO aura.conversation_turns (conversation_id, seq, role, content)
			SELECT $1, n, 'assistant', 'x' FROM generate_series(1, $2::int) n`, chat, turns); err != nil {
			t.Fatal(err)
		}
		want[chat] = turns
	}
	migrateToVersion(t, ctx, migrateURL, admin, version)
	for chat, seen := range want {
		if n := count(t, ctx, admin, `SELECT seen_seq FROM aura.conversations WHERE id = $1`, chat); int(n) != seen {
			t.Errorf("a chat of %d turns is seen up to %d", seen, n)
		}
	}
}
