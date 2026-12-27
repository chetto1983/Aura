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

// The chats the scheduler opened for a task ("⏰ …") stay to be read, and their live tasks answer in
// the main chat from then on. One that waits for an approval keeps its chat, where its card is closed,
// and so do a quiet job, a task of another chat and one that is over. Going back brings none back.
func TestMigrateTheTasksOfTheClockChatsLoseThem(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	version := versionOf(t, "conversations_seen")
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate_clock_chats")
	migrateToVersion(t, ctx, migrateURL, admin, version-1)

	person, clock, other := uuid.NewString(), uuid.NewString(), uuid.NewString()
	if _, err := admin.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user')`, person, "p-"+person); err != nil {
		t.Fatal(err)
	}
	for id, title := range map[string]string{clock: "⏰ le notizie del giorno", other: "La sveglia ⏰ rotta"} {
		if _, err := admin.Exec(ctx, `INSERT INTO aura.conversations (id, identity_id, title) VALUES ($1, $2, $3)`, id, person, title); err != nil {
			t.Fatal(err)
		}
	}
	tasks := []struct {
		kind, status, chat string
		keeps              bool
	}{
		{"agent_job", "active", clock, false},
		{"reminder", "active", clock, false},
		{"agent_job", "paused", clock, false},
		{"agent_job", "pending_approval", clock, true},
		{"agent_job", "cancelled", clock, true},
		{"memory_tidy", "active", clock, true},
		{"proposals", "active", clock, true},
		{"reminder", "active", other, true},
	}
	ids := make([]string, len(tasks))
	for i, task := range tasks {
		ids[i] = uuid.NewString()
		if _, err := admin.Exec(ctx, `INSERT INTO aura.scheduler_tasks (id, kind, schedule_kind, every_minutes, payload, status, notify_route, paused_reason, identity_id, origin_conversation_id)
			VALUES ($1, $2, 'every', 60, '{}', $3::text, 'stdout', CASE WHEN $3::text = 'paused' THEN 'operator' END, $4, $5)`,
			ids[i], task.kind, task.status, person, task.chat); err != nil {
			t.Fatal(err)
		}
	}
	holds := func(step string) {
		t.Helper()
		for i, task := range tasks {
			if n := count(t, ctx, admin, `SELECT count(*) FROM aura.scheduler_tasks WHERE id = $1 AND origin_conversation_id = $2`, ids[i], task.chat); (n == 1) != task.keeps {
				t.Errorf("%s: a %s %s keeps its chat: %t, want %t", step, task.status, task.kind, n == 1, task.keeps)
			}
		}
		if n := count(t, ctx, admin, `SELECT count(*) FROM aura.conversations WHERE identity_id = $1`, person); n != 2 {
			t.Errorf("%s: %d chats are left, want both", step, n)
		}
	}
	migrateToVersion(t, ctx, migrateURL, admin, version)
	holds("up")
	migrateToVersion(t, ctx, migrateURL, admin, version-1)
	holds("down")
}
