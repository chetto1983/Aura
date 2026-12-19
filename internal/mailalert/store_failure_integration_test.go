//go:build db_integration

package mailalert

//	go test -tags db_integration -run 'TestTheFailure|TestTwoTicksTellTheAlarm|TestADeferredTagPass' ./internal/mailalert/

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/dbtest/pgtest"
)

// The run of failures lives in Postgres: a tick over a new Store, as after a restart, counts the
// hour from the first failure; a good tick ends it; a later failure starts a new hour.
func TestTheFailureStateSurvivesARestart(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	now := time.Now().UTC().Truncate(time.Second)
	g := tickWorld(now)
	g.failAccounts = true
	watch := func() *Watch { return &Watch{Mail: g, CRM: &fakeCRM{}, Ledger: NewStore(pool)} }

	alarmAt := func(since, told time.Duration) string {
		return alarmText(causeMail, now.Add(since), now.Add(told), time.UTC)
	}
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
	if out, err := at(watch(), time.Hour); err != nil || out.Notice != alarmAt(0, time.Hour) {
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
	if out, err := at(watch(), 150*time.Minute); err != nil || out.Notice != alarmAt(90*time.Minute, 150*time.Minute) {
		t.Fatalf("a later failure did not alarm again: %q, %v", out.Notice, err)
	}
}

// Two ticks racing for the same alarm tell it once between them.
func TestTwoTicksTellTheAlarmOnce(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	store := NewStore(pool)
	now := time.Now().UTC()
	if _, _, err := store.Fail(ctx, owner, now.Add(-2*time.Hour), time.Hour); err != nil {
		t.Fatalf("first failure: %v", err)
	}
	var wg sync.WaitGroup
	told := make(chan bool, 8)
	for range 8 {
		wg.Go(func() {
			_, alarm, err := store.Fail(ctx, owner, now, time.Hour)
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

// Each account counts its own hour in Postgres: an account is named once when its hour is out,
// forgotten when it reads again, and the map round-trips through jsonb and the list through text[]
// as it was given, an empty one included.
func TestTheFailureAccountsAreNamedOnce(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	owner, other := pgtest.SeedIdentity(t, pool, "mailalert"), pgtest.SeedIdentity(t, pool, "mailalert")
	store := NewStore(pool)
	t0 := time.Now().UTC().Truncate(time.Microsecond)
	step := func(who string, at time.Duration, failing []string, want ...string) {
		t.Helper()
		got, err := store.FailAccounts(ctx, who, t0.Add(at), time.Hour, failing)
		if err != nil || len(got) != len(want) {
			t.Fatalf("FailAccounts(%v at %v) = %v, %v, want %v", failing, at, got, err, want)
		}
		for i := range want {
			if got[i].Account != want[i] {
				t.Fatalf("FailAccounts(%v at %v) = %v, want %v", failing, at, got, want)
			}
		}
	}
	step(owner, 0, []string{}) // no row yet, nothing failing
	step(owner, 0, []string{"a2"})
	step(owner, 30*time.Minute, []string{"a1", "a2"})
	step(owner, 59*time.Minute+59*time.Second, []string{"a1", "a2"})
	step(owner, time.Hour, []string{"a1", "a2"}, "a2")
	step(owner, 90*time.Minute, []string{"a1", "a2"}, "a1")
	step(owner, 91*time.Minute, []string{"a1", "a2"})
	step(owner, 100*time.Minute, []string{"a1"}) // a2 reads again
	step(owner, 101*time.Minute, []string{"a1", "a2"})
	step(owner, 161*time.Minute, []string{"a1", "a2"}, "a2")
	step(other, 161*time.Minute, []string{"a2"}) // another person's accounts are their own
	got, err := store.FailAccounts(ctx, owner, t0.Add(162*time.Minute), time.Hour, []string{"a1"})
	if err != nil || len(got) != 0 {
		t.Fatalf("%v, %v", got, err)
	}
}

// A failed tag pass is due again after the retry, not at the next tick; a pass the person's row
// never had is created with the defaults.
func TestADeferredTagPassIsDueInAnHour(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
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
