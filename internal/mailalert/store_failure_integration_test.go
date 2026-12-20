//go:build db_integration

package mailalert

//	go test -tags db_integration -run 'TestTheFailure|TestTwoTicksTellTheAlarm|TestAStretchKeeps|TestADeferredTagPass' ./internal/mailalert/

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/db"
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
	if _, _, err := store.Fail(ctx, owner, now.Add(-2*time.Hour), time.Hour, causeModel); err != nil {
		t.Fatalf("first failure: %v", err)
	}
	var wg sync.WaitGroup
	told := make(chan bool, 8)
	for range 8 {
		wg.Go(func() {
			_, alarm, err := store.Fail(ctx, owner, now, time.Hour, causeMail)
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

// m8 and Ruling 13 at the database: a stretch keeps the cause it began with, whatever cause a later
// failure has; a tick that shows another cause working leaves it running; one that shows its own
// cause working ends it, and the next stretch starts under its own cause.
func TestAStretchKeepsTheCauseItBeganWith(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	store := NewStore(pool)
	t0 := time.Now().UTC().Truncate(time.Microsecond)
	if _, alarm, err := store.Fail(ctx, owner, t0, time.Hour, causeContext); err != nil || alarm {
		t.Fatalf("first: %v, %v", alarm, err)
	}
	if err := store.ClearFailing(ctx, owner, []string{causeMail, causeModel}); err != nil {
		t.Fatal(err)
	}
	got, alarm, err := store.Fail(ctx, owner, t0.Add(time.Hour), time.Hour, causeModel)
	if err != nil || !alarm || got.Cause != causeContext || !got.Since.Equal(t0) {
		t.Fatalf("claim: %+v, %v, %v", got, alarm, err)
	}
	if err := store.ClearFailing(ctx, owner, []string{causeContext}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Fail(ctx, owner, t0.Add(2*time.Hour), time.Hour, causeMail); err != nil {
		t.Fatal(err)
	}
	got, alarm, err = store.Fail(ctx, owner, t0.Add(3*time.Hour), time.Hour, causeModel)
	if err != nil || !alarm || got.Cause != causeMail || !got.Since.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("a new stretch: %+v, %v, %v", got, alarm, err)
	}
	// A stretch begun before 0182 kept no cause: it is told as the claiming tick's, and any cause
	// shown working ends it.
	err = db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE aura.mail_alert_settings SET failing_since = $1, failing_cause = NULL, failing_alarmed = false`, t0)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, alarm, err = store.Fail(ctx, owner, t0.Add(time.Hour), time.Hour, causeModel)
	if err != nil || !alarm || got.Cause != causeModel || !got.Since.Equal(t0) {
		t.Fatalf("a stretch with no cause: %+v, %v, %v", got, alarm, err)
	}
	if err := store.ClearFailing(ctx, owner, []string{causeMail}); err != nil {
		t.Fatal(err)
	}
	if _, alarm, err := store.Fail(ctx, owner, t0.Add(2*time.Hour), time.Hour, causeModel); err != nil || alarm {
		t.Fatalf("the causeless stretch was not ended: %v, %v", alarm, err)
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

// Clearing every cause (the switch-off) ends a stretch whatever it began with, a stretch whose
// cause the row does not say included, and the Activity panel's outage with it.
func TestClearingEveryCauseEndsAnyOutage(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert-clear")
	store := NewStore(pool)
	for _, cause := range append(Causes(), "") {
		if _, _, err := store.Fail(ctx, owner, time.Now(), time.Hour, causeMail); err != nil {
			t.Fatalf("Fail: %v", err)
		}
		if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE aura.mail_alert_settings SET failing_cause = NULLIF($2, '') WHERE identity_id = $1`, owner, cause)
			return err
		}); err != nil {
			t.Fatalf("set the cause %q: %v", cause, err)
		}
		if outage, err := store.Outage(ctx, owner); err != nil || outage.Since.IsZero() {
			t.Fatalf("cause %q: outage = %+v, %v; want one open", cause, outage, err)
		}
		if err := store.ClearFailing(ctx, owner, Causes()); err != nil {
			t.Fatalf("ClearFailing: %v", err)
		}
		if outage, err := store.Outage(ctx, owner); err != nil || !outage.Since.IsZero() {
			t.Errorf("cause %q: outage after clearing every cause = %+v, %v; want none", cause, outage, err)
		}
	}
}
