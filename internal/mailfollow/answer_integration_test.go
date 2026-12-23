//go:build db_integration

package mailfollow

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/dbtest/pgtest"
)

func expiredRow(t *testing.T, s *Store, owner, thread string) Follow {
	t.Helper()
	row := upsert(t, s, owner, conversation(thread))
	if !move(t, s, owner, row.ID, StateOpen, StateExpired, time.Time{}, time.Time{}) {
		t.Fatal("open to expired")
	}
	return row
}

func press(s *Store, owner string, id int64, a Action) error {
	_, err := s.Answer(context.Background(), owner, id, a, t0.Add(96*time.Hour), time.UTC)
	return err
}

func TestAnswerTwiceChangesOnce(t *testing.T) {
	s, owner := storeFor(t)
	// A dropped row takes no answer at all; a postponed one is open again, so it can still be dropped.
	for thread, c := range map[string]struct {
		first   Action
		refused []Action
	}{
		"t-1": {ActionLater, []Action{ActionLater, ActionContinue}},
		"t-2": {ActionDrop, []Action{ActionDrop, ActionLater, ActionContinue}},
	} {
		row := expiredRow(t, s, owner, thread)
		if err := press(s, owner, row.ID, c.first); err != nil {
			t.Fatalf("%c: %v", c.first, err)
		}
		changed := list(t, s, owner)
		for _, again := range c.refused {
			if err := press(s, owner, row.ID, again); !errors.Is(err, ErrUnknown) {
				t.Fatalf("%c after %c: %v", again, c.first, err)
			}
		}
		for i, got := range list(t, s, owner) {
			if got != changed[i] {
				t.Fatalf("a second press changed %+v into %+v", changed[i], got)
			}
		}
	}
}

func TestAnswerUnderARaceWinsOnce(t *testing.T) {
	s, owner := storeFor(t)
	for thread, a := range map[string]Action{"t-1": ActionDrop, "t-2": ActionLater} {
		row := expiredRow(t, s, owner, thread)
		won := 0
		for _, err := range race(8, func(int) error { return press(s, owner, row.ID, a) }) {
			switch {
			case err == nil:
				won++
			case !errors.Is(err, ErrUnknown):
				t.Fatal(err)
			}
		}
		if won != 1 {
			t.Fatalf("%c: %d presses won", a, won)
		}
	}
}

func TestAnswerDropsEveryWatchedRow(t *testing.T) {
	s, owner := storeFor(t)
	open := upsert(t, s, owner, conversation("t-1"))
	undelivered := upsert(t, s, owner, conversation("t-2"))
	if !move(t, s, owner, undelivered.ID, StateOpen, StateUndelivered, time.Time{}, time.Time{}) {
		t.Fatal("open to undelivered")
	}
	for _, id := range []int64{open.ID, undelivered.ID} {
		if err := press(s, owner, id, ActionDrop); err != nil {
			t.Fatal(err)
		}
	}
	for _, got := range list(t, s, owner) {
		if got.State != StateDropped {
			t.Fatalf("row %+v", got)
		}
	}
}

func TestAnswerStaysInItsIdentity(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	s := NewStore(pool)
	owner, other := pgtest.SeedIdentity(t, pool, "mailfollow"), pgtest.SeedIdentity(t, pool, "mailfollow")
	row := expiredRow(t, s, owner, "t-1")
	if err := press(s, other, row.ID, ActionDrop); !errors.Is(err, ErrUnknown) {
		t.Fatalf("another identity: %v", err)
	}
	if got := only(t, s, owner); got.State != StateExpired {
		t.Fatalf("row %+v", got)
	}
}

func TestAnswerContinueReopensAnUndeliveredRow(t *testing.T) {
	s, owner := storeFor(t)
	row := upsert(t, s, owner, conversation("t-1"))
	if !move(t, s, owner, row.ID, StateOpen, StateUndelivered, time.Time{}, time.Time{}) {
		t.Fatal("open to undelivered")
	}
	if got := only(t, s, owner); got.State != StateUndelivered {
		t.Fatalf("row %+v", got)
	}
	if err := press(s, owner, row.ID, ActionContinue); err != nil {
		t.Fatal(err)
	}
	// The stored deadline had passed: three working days from the press.
	want := micro(AddWorkdays(t0.Add(96*time.Hour), 3, time.UTC))
	if got := only(t, s, owner); got.State != StateOpen || !got.Deadline.Equal(want) {
		t.Fatalf("row %+v", got)
	}
}

func TestSweepExpiresOnlyTheDeadlineItRead(t *testing.T) {
	s, owner := storeFor(t)
	upsert(t, s, owner, conversation("t-1"))
	read := only(t, s, owner)
	moved := conversation("t-1")
	moved.Deadline = t0.Add(240 * time.Hour)
	upsert(t, s, owner, moved)
	ctx := context.Background()
	if ok, err := s.Expire(ctx, owner, read.ID, read.Deadline, t0); err != nil || ok {
		t.Fatalf("an old deadline expired the row: %v, %v", ok, err)
	}
	read = only(t, s, owner)
	line := t0.Add(time.Hour)
	if ok, err := s.Expire(ctx, owner, read.ID, read.Deadline, line); err != nil || !ok {
		t.Fatalf("expire: %v, %v", ok, err)
	}
	if got := only(t, s, owner); got.State != StateExpired || !got.LineAt.Equal(micro(line)) || !got.Deadline.Equal(read.Deadline) {
		t.Fatalf("row %+v", got)
	}
	if ok, err := s.Expire(ctx, owner, read.ID, read.Deadline, time.Time{}); err != nil || ok {
		t.Fatalf("expired twice: %v, %v", ok, err)
	}
	// An expired row is watched, so its line moves too.
	if err := s.MoveLine(ctx, owner, read.ID, t0.Add(2*time.Hour), t0.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s, owner); !got.LineAt.Equal(micro(t0.Add(3 * time.Hour))) {
		t.Fatalf("line %s", got.LineAt)
	}
}

func TestSweepPostponesOnlyTheDeadlineItRead(t *testing.T) {
	s, owner := storeFor(t)
	read := upsert(t, s, owner, conversation("t-1"))
	ctx := context.Background()
	next, line := t0.Add(240*time.Hour), t0.Add(time.Hour)
	if ok, err := s.Postpone(ctx, owner, read.ID, read.Deadline.Add(time.Hour), next, line); err != nil || ok {
		t.Fatalf("another deadline was postponed: %v, %v", ok, err)
	}
	if ok, err := s.Postpone(ctx, owner, read.ID, read.Deadline, next, line); err != nil || !ok {
		t.Fatalf("postpone: %v, %v", ok, err)
	}
	got := only(t, s, owner)
	if got.State != StateOpen || !got.Deadline.Equal(micro(next)) || !got.LineAt.Equal(micro(line)) ||
		!got.ChangedAt.Equal(read.ChangedAt) {
		t.Fatalf("row %+v", got)
	}
	if !move(t, s, owner, got.ID, StateOpen, StateUndelivered, time.Time{}, time.Time{}) {
		t.Fatal("open to undelivered")
	}
	if ok, err := s.Postpone(ctx, owner, got.ID, got.Deadline, next.Add(time.Hour), line); err != nil || ok {
		t.Fatalf("a closed row was postponed: %v, %v", ok, err)
	}
	if err := s.MoveLine(ctx, owner, got.ID, t0.Add(2*time.Hour), t0.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got = only(t, s, owner); !got.LineAt.Equal(micro(t0.Add(3 * time.Hour))) {
		t.Fatalf("line %s", got.LineAt)
	}
}
