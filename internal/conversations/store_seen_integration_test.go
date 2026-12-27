//go:build db_integration

package conversations

import (
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/llm"
)

// The list marks a chat where Aura wrote after the last turn its person had on screen.
func TestAChatIsUnreadUntilItsLastAnswerIsSeen(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	owner, ctx := newPerson(t, pool)
	chat, err := s.EnsureMain(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	unread := func(step string, want bool) {
		t.Helper()
		list, err := s.ListForIdentity(ctx, owner, false)
		if err != nil || len(list) != 1 || list[0].Unread != want {
			t.Errorf("%s: %+v, %v; want unread %t", step, list, err, want)
		}
	}
	add := func(role, key string) {
		t.Helper()
		if err := s.AppendTurn(ctx, AppendTurnParams{ConversationID: chat.ID, Role: role, Content: "x", DeliveryKey: key}); err != nil {
			t.Fatal(err)
		}
	}
	see := func(seq int) {
		t.Helper()
		if n, err := s.SeeForIdentity(ctx, chat.ID, owner, seq); err != nil || n != 1 {
			t.Fatalf("see %d = %d, %v", seq, n, err)
		}
	}
	unread("nothing written", false)
	add(llm.RoleUser, "")
	unread("the person wrote", false)
	add(llm.RoleAssistant, "")
	unread("Aura answered", true)
	see(2)
	unread("seen", false)
	add(llm.RoleAssistant, "run:1")
	add(llm.RoleAssistant, "run:2")
	see(3)
	unread("one of two results seen", true)
	see(4)
	see(2)
	unread("a device that reports late", false)
	see(math.MaxInt)
	add(llm.RoleAssistant, "run:3")
	unread("an answer after a turn that did not exist", true)

	stranger, strangerCtx := newPerson(t, pool)
	if n, err := s.SeeForIdentity(strangerCtx, chat.ID, stranger, 5); err != nil || n != 0 {
		t.Errorf("a stranger's look = %d, %v, want no row", n, err)
	}
	unread("a stranger looked", true)
}

// While Aura works, her turns hold only calls: a chat left meanwhile gets its dot with the answer, or
// with a card that waits for the person, until they have seen it.
func TestAChatWhereAuraStillWorksIsNotUnread(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	owner, ctx := newPerson(t, pool)
	chat, err := s.EnsureMain(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	unread := func(step string, want bool) {
		t.Helper()
		if list, err := s.ListForIdentity(ctx, owner, false); err != nil || len(list) != 1 || list[0].Unread != want {
			t.Errorf("%s: %+v, %v; want unread %t", step, list, err, want)
		}
	}
	add := func(role, content, calls string) {
		t.Helper()
		p := AppendTurnParams{ConversationID: chat.ID, Role: role, Content: content}
		if calls != "" {
			p.ToolCalls = []byte(calls)
		}
		if err := s.AppendTurn(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	const call = `[{"id":"call-1","type":"function","function":{"name":"web_fetch","arguments":"{}"}}]`
	add(llm.RoleUser, "x", "")
	add(llm.RoleAssistant, "", call)
	unread("a call runs", false)
	exec := func(sql string) {
		t.Helper()
		if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, chat.ID, owner)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO aura.paused_states (token, conversation_id, identity_id, kind, question, tool_call_id) VALUES (gen_random_uuid(), $1, $2, 'approval', 'x', 'call-1')`)
	unread("a card waits", true)
	if _, err := s.SeeForIdentity(ctx, chat.ID, owner, 2); err != nil {
		t.Fatal(err)
	}
	unread("the card was seen", false)
	exec(`UPDATE aura.paused_states SET resumed_at = now() WHERE conversation_id = $1 AND identity_id = $2`)
	add(llm.RoleAssistant, "", call)
	unread("the card is answered and Aura works on", false)
	add(llm.RoleAssistant, strings.Repeat("a long answer ", 10000), "")
	unread("she answered", true)
}

// Two devices and a result at once: the furthest look wins, and none hides the result.
func TestTwoDevicesLookWhileAResultArrives(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	owner, ctx := newPerson(t, pool)
	chat, err := s.EnsureMain(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if err := s.AppendTurn(ctx, AppendTurnParams{ConversationID: chat.ID, Role: llm.RoleAssistant, Content: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	var devices sync.WaitGroup
	for _, seq := range []int{5, 1, 3, 4, 2} {
		devices.Go(func() {
			if _, err := s.SeeForIdentity(ctx, chat.ID, owner, seq); err != nil {
				t.Error(err)
			}
		})
	}
	devices.Go(func() {
		if err := s.AppendTurn(ctx, AppendTurnParams{ConversationID: chat.ID, Role: llm.RoleAssistant, Content: "x", DeliveryKey: "run:1"}); err != nil {
			t.Error(err)
		}
	})
	devices.Wait()
	var seen int
	if err := s.scoped(ctx, func(q *sqlc.Queries) error {
		id, err := db.ParseUUID("identity_id", owner)
		if err != nil {
			return err
		}
		row, err := q.GetMainConversationForIdentity(ctx, id)
		seen = int(row.SeenSeq)
		return err
	}); err != nil || seen != 5 {
		t.Errorf("seen %d, %v, want 5", seen, err)
	}
}

// Looking changes neither the chat's place in the list nor the version an export's delete waits for,
// and works on a chat that is being deleted.
func TestLookingIsNotUsingTheChat(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	owner, ctx := newPerson(t, pool)
	chat, err := s.EnsureMain(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendTurn(ctx, AppendTurnParams{ConversationID: chat.ID, Role: llm.RoleAssistant, Content: "x"}); err != nil {
		t.Fatal(err)
	}
	before, err := s.GetForIdentity(ctx, chat.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SeeForIdentity(ctx, chat.ID, owner, 1); err != nil {
		t.Fatal(err)
	}
	after, err := s.GetForIdentity(ctx, chat.ID, owner)
	if err != nil || after.LastActiveAt != before.LastActiveAt || after.SnapshotVersion != before.SnapshotVersion {
		t.Errorf("after a look %+v, %v; want %+v", after, err, before)
	}
}
