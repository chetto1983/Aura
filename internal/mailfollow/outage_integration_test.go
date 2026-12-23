//go:build db_integration

package mailfollow

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// failLists is one failed listing at now, with the sweep's own hour and day.
func failLists(t *testing.T, s *Store, owner string, now time.Time) bool {
	t.Helper()
	tell, err := s.FailLists(context.Background(), owner, now, now.Add(-outageAfter), now.Add(-outageEvery))
	if err != nil {
		t.Fatal(err)
	}
	return tell
}

func onAccount(account, thread string) Follow {
	f := conversation(thread)
	f.Account = account
	return f
}

func TestSweepClaimsAWholeOutageOnceForEveryAccount(t *testing.T) {
	s, owner := storeFor(t)
	ctx := context.Background()
	upsert(t, s, owner, onAccount("a1", "t-1"))
	upsert(t, s, owner, onAccount("a2", "t-2"))
	closed := upsert(t, s, owner, onAccount("a3", "t-3"))
	move(t, s, owner, closed.ID, StateOpen, StateAnswered, time.Time{}, time.Time{})
	// a1 failed alone first, so it is due before a2.
	if err := s.MarkFailing(ctx, owner, "a1", t0); err != nil {
		t.Fatal(err)
	}
	if failLists(t, s, owner, t0.Add(30*time.Minute)) {
		t.Fatal("told before the hour")
	}
	for _, f := range list(t, s, owner) {
		since := map[string]time.Time{"a1": micro(t0), "a2": micro(t0.Add(30 * time.Minute))}[f.Account]
		if !f.FailingSince.Equal(since) || f.ListsFailed != (f.State == StateOpen) || !f.FailureNotice.IsZero() {
			t.Fatalf("marked %+v", f)
		}
	}
	var told atomic.Int32
	at := t0.Add(time.Hour)
	for _, err := range race(8, func(int) error {
		tell, err := s.FailLists(ctx, owner, at, at.Add(-outageAfter), at.Add(-outageEvery))
		if tell {
			told.Add(1)
		}
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if told.Load() != 1 {
		t.Fatalf("told %d times", told.Load())
	}
	// a2 comes due half an hour later: the sentence has spoken for it.
	if failLists(t, s, owner, t0.Add(2*time.Hour)) {
		t.Fatal("told again for the other account")
	}
	for _, account := range []string{"a1", "a2"} {
		if claimed, err := s.ClaimOutageNotice(ctx, owner, account, t0.Add(3*time.Hour), t0.Add(-21*time.Hour)); err != nil || claimed {
			t.Fatalf("%s: its own sentence the same day: %v, %v", account, claimed, err)
		}
	}
	if !failLists(t, s, owner, t0.Add(25*time.Hour)) {
		t.Fatal("not told the next day")
	}
}

// An account told of on a row that has since closed has had its day.
func TestSweepReadsTheDayOfAWholeOutageOnEveryRowOfTheAccount(t *testing.T) {
	s, owner := storeFor(t)
	open := upsert(t, s, owner, onAccount("a1", "t-1"))
	told := upsert(t, s, owner, onAccount("a1", "t-2"))
	move(t, s, owner, open.ID, StateOpen, StateDropped, time.Time{}, time.Time{})
	if failLists(t, s, owner, t0) || !failLists(t, s, owner, t0.Add(time.Hour)) {
		t.Fatal("told once the hour has passed")
	}
	move(t, s, owner, told.ID, StateOpen, StateDropped, time.Time{}, time.Time{})
	move(t, s, owner, open.ID, StateDropped, StateOpen, time.Time{}, time.Time{})
	if failLists(t, s, owner, t0.Add(2*time.Hour)) || failLists(t, s, owner, t0.Add(4*time.Hour)) {
		t.Fatal("told again the same day")
	}
}

func TestSweepEndsAWholeOutageWithAGoodReadOrANewFollow(t *testing.T) {
	s, owner := storeFor(t)
	upsert(t, s, owner, onAccount("a1", "t-1"))
	for name, end := range map[string]func(){
		"a good read": func() {
			if err := s.ClearFailing(context.Background(), owner, "a1"); err != nil {
				t.Fatal(err)
			}
		},
		"a new follow": func() { upsert(t, s, owner, onAccount("a1", "t-1")) },
	} {
		failLists(t, s, owner, t0)
		end()
		if got := only(t, s, owner); !got.FailingSince.IsZero() || got.ListsFailed {
			t.Fatalf("%s: %+v", name, got)
		}
	}
}
