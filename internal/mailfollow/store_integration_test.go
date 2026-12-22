//go:build db_integration

// The live-Postgres tier of the follow-ups: one row per conversation, the cap under a race, the
// compare-and-swap, and one person's rows out of another's reach.
//
//	go test -tags db_integration -run 'TestUpsert|TestRowsStay|TestTransition' ./internal/mailfollow/
package mailfollow

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/dbtest/pgtest"
)

func storeFor(t *testing.T) (*Store, string) {
	t.Helper()
	pool := pgtest.MigratedPool(t)
	return NewStore(pool), pgtest.SeedIdentity(t, pool, "mailfollow")
}

var t0 = time.Date(2026, 12, 18, 9, 30, 15, 123456789, time.UTC)

func conversation(thread string) Follow {
	return Follow{
		Account: "a1", ThreadID: thread, AnchorID: "41", Counterpart: "Mario Rossi", Subject: "Ricambi è",
		AnchorAt: t0, LineAt: t0, Deadline: t0.Add(72 * time.Hour),
	}
}

func upsert(t *testing.T, s *Store, owner string, f Follow) Follow {
	t.Helper()
	got, err := s.Upsert(context.Background(), owner, f)
	if err != nil {
		t.Fatalf("upsert %s: %v", f.ThreadID, err)
	}
	return got
}

func list(t *testing.T, s *Store, owner string) []Follow {
	t.Helper()
	got, err := s.List(context.Background(), owner, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func move(t *testing.T, s *Store, owner string, id int64, from, to State, deadline, lineAt time.Time) bool {
	t.Helper()
	ok, err := s.Transition(context.Background(), owner, id, from, to, deadline, lineAt)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func micro(at time.Time) time.Time { return at.Truncate(time.Microsecond) }

func TestUpsertKeepsOneRowPerConversation(t *testing.T) {
	s, owner := storeFor(t)
	first := conversation("t-1")
	first.Origin = uuid.NewString()
	got := upsert(t, s, owner, first)
	if got.ID == 0 || got.State != StateOpen || got.Origin != first.Origin || got.Subject != first.Subject ||
		got.Counterpart != first.Counterpart || !got.AnchorAt.Equal(micro(t0)) || !got.Deadline.Equal(micro(first.Deadline)) {
		t.Fatalf("stored %+v", got)
	}

	older := conversation("t-1")
	older.AnchorID, older.AnchorAt, older.LineAt = "12", t0.Add(-time.Hour), t0.Add(-time.Hour)
	older.Deadline = t0.Add(96 * time.Hour)
	again := upsert(t, s, owner, older)
	rows := list(t, s, owner)
	if len(rows) != 1 || again.ID != got.ID || rows[0] != again {
		t.Fatalf("rows %+v", rows)
	}
	if !again.Deadline.Equal(micro(older.Deadline)) || again.AnchorID != "12" || !again.LineAt.Equal(micro(t0)) {
		t.Fatalf("second upsert %+v", again)
	}
	if again.Origin != first.Origin {
		t.Fatalf("a follow with no conversation must keep the one it had: %q", again.Origin)
	}

	if !move(t, s, owner, got.ID, StateOpen, StateDropped, time.Time{}, time.Time{}) {
		t.Fatal("open to dropped")
	}
	if reopened := upsert(t, s, owner, conversation("t-1")); reopened.State != StateOpen || reopened.ID != got.ID {
		t.Fatalf("reopened %+v", reopened)
	}
}

func fill(t *testing.T, s *Store, owner string, n int) []Follow {
	t.Helper()
	out := make([]Follow, 0, n)
	for i := range n {
		out = append(out, upsert(t, s, owner, conversation("t-"+strconv.Itoa(i))))
	}
	return out
}

func TestUpsertRefusesTheFiftyFirst(t *testing.T) {
	s, owner := storeFor(t)
	rows := fill(t, s, owner, MaxOpen)
	if _, err := s.Upsert(context.Background(), owner, conversation("over")); !errors.Is(err, ErrTooMany) {
		t.Fatalf("the 51st: %v", err)
	}
	if got := list(t, s, owner); len(got) != MaxOpen {
		t.Fatalf("%d rows after the refusal", len(got))
	}
	upsert(t, s, owner, conversation("t-0")) // moving an open row's deadline adds nothing
	move(t, s, owner, rows[1].ID, StateOpen, StateDropped, time.Time{}, time.Time{})
	upsert(t, s, owner, conversation("over")) // a closed row does not count
	if _, err := s.Upsert(context.Background(), owner, conversation("t-1")); !errors.Is(err, ErrTooMany) {
		t.Fatalf("reopening by a follow at the cap: %v", err)
	}
}

func race(n int, f func(i int) error) []error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-start
			errs[i] = f(i)
		})
	}
	close(start)
	wg.Wait()
	return errs
}

func TestUpsertHoldsTheCapUnderARace(t *testing.T) {
	s, owner := storeFor(t)
	fill(t, s, owner, MaxOpen-1)
	errs := race(8, func(i int) error {
		_, err := s.Upsert(context.Background(), owner, conversation("race-"+strconv.Itoa(i)))
		return err
	})
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrTooMany):
			t.Fatal(err)
		}
	}
	if won != 1 || len(list(t, s, owner)) != MaxOpen {
		t.Fatalf("%d won, %d rows", won, len(list(t, s, owner)))
	}
}

func TestUpsertOfOneConversationTwiceAtOnceKeepsOneRow(t *testing.T) {
	s, owner := storeFor(t)
	for _, err := range race(8, func(int) error {
		_, err := s.Upsert(context.Background(), owner, conversation("same"))
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := list(t, s, owner); len(got) != 1 {
		t.Fatalf("rows %+v", got)
	}
}

func TestRowsStayInTheirIdentity(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	s := NewStore(pool)
	a, b := pgtest.SeedIdentity(t, pool, "mailfollow"), pgtest.SeedIdentity(t, pool, "mailfollow")
	row := upsert(t, s, a, conversation("t-1"))
	if got := list(t, s, b); len(got) != 0 {
		t.Fatalf("B lists %+v", got)
	}
	if move(t, s, b, row.ID, StateOpen, StateDropped, time.Time{}, time.Time{}) {
		t.Fatal("B moved A's row")
	}
	if got := list(t, s, a); len(got) != 1 || got[0] != row {
		t.Fatalf("A's row changed: %+v", got)
	}
}

func TestTransitionIsCompareAndSwap(t *testing.T) {
	s, owner := storeFor(t)
	row := upsert(t, s, owner, conversation("t-1"))
	if !move(t, s, owner, row.ID, StateOpen, StateDropped, time.Time{}, time.Time{}) {
		t.Fatal("open to dropped")
	}
	if move(t, s, owner, row.ID, StateOpen, StateDropped, time.Time{}, time.Time{}) {
		t.Fatal("the second open to dropped must lose")
	}
	got := list(t, s, owner)[0]
	if got.State != StateDropped || !got.Deadline.Equal(row.Deadline) || !got.LineAt.Equal(row.LineAt) ||
		!got.ChangedAt.After(row.ChangedAt) {
		t.Fatalf("zero times must leave their columns: %+v", got)
	}
	deadline, line := t0.Add(240*time.Hour), t0.Add(time.Hour)
	if !move(t, s, owner, row.ID, StateDropped, StateOpen, deadline, line) {
		t.Fatal("dropped to open")
	}
	move(t, s, owner, row.ID, StateOpen, StateAnswered, time.Time{}, t0.Add(-time.Hour))
	got = list(t, s, owner)[0]
	if !got.Deadline.Equal(micro(deadline)) || !got.LineAt.Equal(micro(line)) {
		t.Fatalf("deadline %s, line %s: line_at never moves back", got.Deadline, got.LineAt)
	}
}

func TestRowsStayOrderedOpenThenRecentlyClosed(t *testing.T) {
	s, owner := storeFor(t)
	later, sooner, closed := conversation("later"), conversation("sooner"), conversation("closed")
	later.Deadline = t0.Add(200 * time.Hour)
	upsert(t, s, owner, later)
	row := upsert(t, s, owner, closed)
	upsert(t, s, owner, sooner)
	move(t, s, owner, row.ID, StateOpen, StateDropped, time.Time{}, time.Time{})
	got := list(t, s, owner)
	if len(got) != 3 || got[0].ThreadID != "sooner" || got[1].ThreadID != "later" || got[2].ThreadID != "closed" {
		t.Fatalf("order %+v", got)
	}
	recent, err := s.List(context.Background(), owner, time.Now().Add(time.Hour))
	if err != nil || len(recent) != 2 {
		t.Fatalf("closed before the bound must be left out: %+v, %v", recent, err)
	}
}
