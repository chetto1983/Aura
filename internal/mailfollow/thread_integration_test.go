//go:build db_integration

package mailfollow

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/dbtest/pgtest"
)

func rowOf(t *testing.T, s *Store, owner string, id int64) (Follow, bool) {
	t.Helper()
	for _, f := range list(t, s, owner) {
		if f.ID == id {
			return f, true
		}
	}
	return Follow{}, false
}

func TestSweepMovesAThreadOnlyFromTheOneItRead(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	s := NewStore(pool)
	owner, other := pgtest.SeedIdentity(t, pool, "mailfollow"), pgtest.SeedIdentity(t, pool, "mailfollow")
	row := upsert(t, s, owner, conversation("t-1"))
	ctx := context.Background()
	for name, c := range map[string]struct{ owner, from string }{"another identity": {other, "t-1"}, "another thread": {owner, "t-0"}} {
		if ok, err := s.MoveThread(ctx, c.owner, row.ID, c.from, "t-2"); err != nil || ok {
			t.Fatalf("%s: %v, %v", name, ok, err)
		}
	}
	if ok, err := s.MoveThread(ctx, owner, row.ID, "t-1", "t-2"); err != nil || !ok {
		t.Fatalf("move: %v, %v", ok, err)
	}
	want := row
	want.ThreadID = "t-2"
	if got := only(t, s, owner); got != want {
		t.Fatalf("the thread alone changes: %+v", got)
	}
	if ok, err := s.MoveThread(ctx, owner, row.ID, "t-1", "t-3"); err != nil || ok {
		t.Fatalf("moved twice from one read: %v, %v", ok, err)
	}
	move(t, s, owner, row.ID, StateOpen, StateExpired, time.Time{}, time.Time{})
	if ok, err := s.MoveThread(ctx, owner, row.ID, "t-2", "t-3"); err != nil || ok {
		t.Fatalf("a row that is not open moved: %v, %v", ok, err)
	}
}

func TestSweepMovesAThreadOntoAnotherRow(t *testing.T) {
	ctx := context.Background()
	for _, state := range []State{StateOpen, StateExpired, StateUndelivered, StateAnswered, StateDropped} {
		s, owner := storeFor(t)
		row, there := upsert(t, s, owner, conversation("t-1")), upsert(t, s, owner, conversation("t-2"))
		elsewhere := upsert(t, s, owner, onAccount("a2", "t-2"))
		move(t, s, owner, elsewhere.ID, StateOpen, StateDropped, time.Time{}, time.Time{})
		if state != StateOpen {
			move(t, s, owner, there.ID, StateOpen, state, time.Time{}, time.Time{})
		}
		// A lost swap leaves the closed row where it is.
		if ok, err := s.MoveThread(ctx, owner, row.ID, "t-0", "t-2"); ok || err != nil && !errors.Is(err, ErrThreadFollowed) {
			t.Fatalf("%s: a lost swap: %v, %v", state, ok, err)
		}
		if got, kept := rowOf(t, s, owner, there.ID); !kept || got.State != state {
			t.Fatalf("%s: a lost swap left %+v", state, got)
		}
		ok, err := s.MoveThread(ctx, owner, row.ID, "t-1", "t-2")
		got, _ := rowOf(t, s, owner, row.ID)
		_, kept := rowOf(t, s, owner, there.ID)
		if state.Watched() {
			if ok || !errors.Is(err, ErrThreadFollowed) || got.ThreadID != "t-1" || !kept {
				t.Errorf("%s: %v, %v, row %+v, the other kept %v", state, ok, err, got, kept)
			}
		} else if !ok || err != nil || got.ThreadID != "t-2" || kept {
			t.Errorf("%s: %v, %v, row %+v, the other kept %v", state, ok, err, got, kept)
		}
		if _, kept := rowOf(t, s, owner, elsewhere.ID); !kept {
			t.Errorf("%s: another account's row went", state)
		}
	}
}

// The whole tick over the real store: the row whose conversation merged goes in silence, twice at once
// included, and the other one tells the reply.
func TestSweepDropsAMergedConversationFromPostgres(t *testing.T) {
	s, owner := storeFor(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	merged := conversation("t-1")
	merged.AnchorID, merged.Deadline = "a1/t-1", now.Add(-time.Hour)
	gone := upsert(t, s, owner, merged)
	kept := conversation("t-2")
	kept.AnchorID, kept.Deadline = "a1/t-2", now.Add(72*time.Hour)
	upsert(t, s, owner, kept)
	mail := newGofer()
	mail.threads["a1/t-1"] = "t-2"
	w := &Watch{Store: s, Mail: ownerMail{mail}, Now: func() time.Time { return now }}
	for _, err := range race(2, func(int) error {
		out, err := w.Tick(context.Background(), owner)
		if out.Notice != "" {
			t.Errorf("told %q", out.Notice)
		}
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := rowOf(t, s, owner, gone.ID); got.State != StateDropped {
		t.Fatalf("row %+v", got)
	}
	replyFrom(mail, "a1", "t-2", "Ada", now.Add(-time.Minute))
	out, err := w.Tick(context.Background(), owner)
	if err != nil || out.Notice != "Ada ha risposto alla tua mail «Ricambi è»." {
		t.Fatalf("%+v, %v", out, err)
	}
}
