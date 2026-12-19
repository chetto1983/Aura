//go:build db_integration

package mailalert

//	go test -tags db_integration -run 'TestTheFailure|TestTwoTicksTellTheAlarm|TestADeferredTagPass' ./internal/mailalert/

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// The run of failures lives in Postgres: a tick over a new Store, as after a restart, counts the
// hour from the first failure; a good tick ends it; a later failure starts a new hour.
func TestTheFailureStateSurvivesARestart(t *testing.T) {
	pool := migratedPool(t)
	ctx := context.Background()
	owner := seedIdentity(t, pool)
	now := time.Now().UTC().Truncate(time.Second)
	g := tickWorld(now)
	g.failAccounts = true
	watch := func() *Watch { return &Watch{Mail: g, CRM: &fakeCRM{}, Ledger: NewStore(pool)} }

	at := func(w *Watch, d time.Duration) (Outcome, error) {
		w.Now = func() time.Time { return now.Add(d) }
		return w.Tick(ctx, owner)
	}
	if _, err := at(watch(), 0); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("first: %v", err)
	}
	if out, err := at(watch(), 59*time.Minute+59*time.Second); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
		t.Fatalf("59 min 59 s: %q, %v", out.Notice, err)
	}
	if out, err := at(watch(), time.Hour); err != nil || out.Notice != mailAlarm {
		t.Fatalf("exactly 1 h: %q, %v", out.Notice, err)
	}
	if out, err := at(watch(), 70*time.Minute); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
		t.Fatalf("told twice: %q, %v", out.Notice, err)
	}
	g.failAccounts = false
	if out, err := at(watch(), 80*time.Minute); err != nil || out.Notice != "" {
		t.Fatalf("recovery: %q, %v", out.Notice, err)
	}
	g.failAccounts = true
	if _, err := at(watch(), 90*time.Minute); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("returning failure: %v", err)
	}
	if out, err := at(watch(), 90*time.Minute+59*time.Minute); !errors.Is(err, ErrUnreachable) || out.Notice != "" {
		t.Fatalf("the old hour was kept: %q, %v", out.Notice, err)
	}
	if out, err := at(watch(), 150*time.Minute); err != nil || out.Notice != mailAlarm {
		t.Fatalf("a later failure did not alarm again: %q, %v", out.Notice, err)
	}
}

// Two ticks racing for the same alarm tell it once between them.
func TestTwoTicksTellTheAlarmOnce(t *testing.T) {
	pool := migratedPool(t)
	ctx := context.Background()
	owner := seedIdentity(t, pool)
	store := NewStore(pool)
	now := time.Now().UTC()
	if _, err := store.Fail(ctx, owner, now.Add(-2*time.Hour), time.Hour); err != nil {
		t.Fatalf("first failure: %v", err)
	}
	var wg sync.WaitGroup
	told := make(chan bool, 8)
	for range 8 {
		wg.Go(func() {
			alarm, err := store.Fail(ctx, owner, now, time.Hour)
			if err != nil {
				t.Errorf("Fail: %v", err)
			}
			told <- alarm
		})
	}
	wg.Wait()
	close(told)
	n := 0
	for alarm := range told {
		if alarm {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the alarm was told %d times", n)
	}
}

// An account is named once while it keeps failing, forgotten when it is read again, and the list
// round-trips through text[] as it was given, an empty one included.
func TestTheFailureAccountsAreNamedOnce(t *testing.T) {
	pool := migratedPool(t)
	ctx := context.Background()
	owner, other := seedIdentity(t, pool), seedIdentity(t, pool)
	store := NewStore(pool)
	step := func(who string, failing []string, want ...string) {
		t.Helper()
		got, err := store.NameAccounts(ctx, who, failing)
		if err != nil || len(got) != len(want) {
			t.Fatalf("NameAccounts(%v) = %v, %v, want %v", failing, got, err, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("NameAccounts(%v) = %v, want %v", failing, got, want)
			}
		}
	}
	step(owner, []string{}) // no row yet, nothing failing
	step(owner, []string{"a2"}, "a2")
	step(owner, []string{"a2"})
	step(owner, []string{"a1", "a2"}, "a1")
	step(owner, []string{})
	step(owner, []string{"a2"}, "a2")
	step(other, []string{"a2"}, "a2") // another person's list is their own
}

// A failed tag pass is due again after the retry, not at the next tick; a pass the person's row
// never had is created with the defaults.
func TestADeferredTagPassIsDueInAnHour(t *testing.T) {
	pool := migratedPool(t)
	ctx := context.Background()
	owner := seedIdentity(t, pool)
	store := NewStore(pool)
	now := time.Now().UTC().Truncate(time.Second)
	if err := store.DeferTags(ctx, owner, now.Add(tagRetryAfter)); err != nil {
		t.Fatalf("DeferTags: %v", err)
	}
	got, err := store.Get(ctx, owner)
	if err != nil || got.Threshold != DefaultThreshold {
		t.Fatalf("settings %+v, %v", got, err)
	}
	if now.Sub(got.TagsReadAt) >= tagPassEvery || now.Add(tagRetryAfter).Sub(got.TagsReadAt) < tagPassEvery {
		t.Fatalf("tags read at %v: due now %v, in an hour %v", got.TagsReadAt, now.Sub(got.TagsReadAt) >= tagPassEvery, now.Add(tagRetryAfter).Sub(got.TagsReadAt) >= tagPassEvery)
	}
}
