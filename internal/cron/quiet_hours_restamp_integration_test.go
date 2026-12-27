//go:build db_integration

package cron

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// heldFixture is one person's mail sweep in Rome, with a run whose notices the tests seed.
type heldFixture struct {
	store  *Store
	pool   *pgxpool.Pool
	person string
	runID  string
}

func newHeldFixture(t *testing.T, ctx context.Context, s *Store, pool *pgxpool.Pool) heldFixture {
	t.Helper()
	person := seedQuietPerson(t, pool)
	params := followSweepParams(t, person)
	params.NotifyRoute, params.TelegramRecipients = string(RouteTelegram), []int64{7}
	task, err := s.CreateTask(ctx, params)
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	t.Cleanup(func() { cleanupTask(t, pool, task.ID) })
	run, err := s.InsertRun(ctx, task.ID, 0)
	if err != nil {
		t.Fatalf("InsertRun: %v", err)
	}
	return heldFixture{store: s, pool: pool, person: person, runID: run.ID}
}

// notice seeds one of the person's notices: status pending held until `after`, or failed on its
// backoff until `after`.
func (f heldFixture) notice(t *testing.T, ctx context.Context, status string, after time.Time) string {
	t.Helper()
	row, err := f.store.InsertPendingNotification(ctx, InsertPendingNotificationParams{
		RunID: f.runID, NotifyRoute: string(RouteTelegram), Body: "«Perché»: ha scritto Bob.", IdentityID: f.person,
		TelegramUserID: 7, Buttons: noticeButtons, NotifyAfter: after, Status: status,
	})
	if err != nil {
		t.Fatalf("seed %s notice: %v", status, err)
	}
	return row.ID
}

func notifyAfterOf(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id string) time.Time {
	t.Helper()
	var at time.Time
	if err := pool.QueryRow(ctx, `SELECT notify_after FROM aura.pending_notifications WHERE id = $1`, id).Scan(&at); err != nil {
		t.Fatalf("read notice %s: %v", id, err)
	}
	return at.UTC()
}

func romeZone(t *testing.T) *time.Location {
	t.Helper()
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	return rome
}

// windowAround builds a window on Rome's clock, the person's, from minutes relative to now.
func windowAround(t *testing.T, fromMinutes, toMinutes int) QuietWindow {
	t.Helper()
	now := time.Now().In(romeZone(t))
	minute := now.Hour()*60 + now.Minute()
	at := func(delta int) int { return ((minute+delta)%(24*60) + 24*60) % (24 * 60) }
	return QuietWindow{Start: at(fromMinutes), End: at(toMinutes)}
}

// Saving the window moves the notices it already holds, and only those: a window active now holds
// them to its new end on the person's clock, a window not active now and "off" release them, and a
// send's backoff, a delivered row and another person's held notice stay where they were. The
// released notice goes out on the next sweep, buttons included, from a dispatcher that never saw
// the save.
func TestSavingQuietHoursMovesTheHeldNotices(t *testing.T) {
	pool := migratedPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s := New(pool)
	a, b := newHeldFixture(t, ctx, s, pool), newHeldFixture(t, ctx, s, pool)
	rome := romeZone(t)
	later := time.Now().Add(8 * time.Hour).UTC().Truncate(time.Second)
	held := a.notice(t, ctx, "pending", later)
	backoff := a.notice(t, ctx, "failed", time.Now().Add(5*time.Minute).UTC().Truncate(time.Second))
	done := a.notice(t, ctx, "pending", later)
	if _, err := pool.Exec(ctx, `UPDATE aura.pending_notifications SET status = 'delivered' WHERE id = $1`, done); err != nil {
		t.Fatal(err)
	}
	theirs := b.notice(t, ctx, "pending", later)
	untouched := map[string]time.Time{}
	for _, id := range []string{backoff, done, theirs} {
		untouched[id] = notifyAfterOf(t, ctx, pool, id)
	}
	stillUntouched := func(step string) {
		t.Helper()
		for id, at := range untouched {
			if got := notifyAfterOf(t, ctx, pool, id); !got.Equal(at) {
				t.Fatalf("%s moved notice %s from %s to %s", step, id, at, got)
			}
		}
	}

	active := windowAround(t, -1, 15)
	if err := s.SetQuietWindow(ctx, a.person, &active, rome); err != nil {
		t.Fatalf("save an active window: %v", err)
	}
	want, ok := active.endIn(rome, time.Now())
	if got := notifyAfterOf(t, ctx, pool, held); !ok || !got.Equal(want) {
		t.Fatalf("held notice at %s, want the new end %s (%v)", got, want, ok)
	}
	stillUntouched("an active window")

	moved := windowAround(t, 120, 180)
	if err := s.SetQuietWindow(ctx, a.person, &moved, rome); err != nil {
		t.Fatalf("move the window: %v", err)
	}
	if got := notifyAfterOf(t, ctx, pool, held); got.After(time.Now()) {
		t.Fatalf("a window not active now still holds the notice until %s", got)
	}
	stillUntouched("a moved window")
	if err := s.SetQuietWindow(ctx, a.person, &active, rome); err != nil {
		t.Fatalf("save the active window again: %v", err)
	}
	if got := notifyAfterOf(t, ctx, pool, held); got.After(time.Now()) {
		t.Fatalf("a released notice was held again until %s", got)
	}

	heldAgain := a.notice(t, ctx, "pending", later)
	if err := s.SetQuietWindow(ctx, a.person, nil, rome); err != nil {
		t.Fatalf("turn off: %v", err)
	}
	if got := notifyAfterOf(t, ctx, pool, heldAgain); got.After(time.Now()) {
		t.Fatalf("off still holds the notice until %s", got)
	}
	stillUntouched("off")

	channel := &buttonChannel{}
	restarted := NewDispatch(nil, DispatchDeps{Store: s, Notifier: &captureNotifier{}, ChannelDeliverer: channel, ButtonDeliverer: channel})
	if err := restarted.sweepNotifications(ctx); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	for _, id := range []string{held, heldAgain} {
		var status string
		if err := pool.QueryRow(ctx, `SELECT status FROM aura.pending_notifications WHERE id = $1`, id).Scan(&status); err != nil || status != "delivered" {
			t.Fatalf("released notice %s is %q, %v; want delivered", id, status, err)
		}
	}
	if !slices.ContainsFunc(channel.offered, func(got []NoticeButton) bool { return slices.Equal(got, noticeButtons) }) {
		t.Fatalf("the released notice went out with %+v, want its buttons", channel.offered)
	}
	stillUntouched("the sweep")
}

// Two saves of one person's window racing leave the held notice at the end of the window that
// was saved last: the lock on the held rows makes them take turns.
func TestRacingQuietHoursSavesAgreeWithTheLastWindow(t *testing.T) {
	pool := migratedPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s := New(pool)
	a := newHeldFixture(t, ctx, s, pool)
	held := a.notice(t, ctx, "pending", time.Now().Add(8*time.Hour))
	rome := romeZone(t)
	windows := []QuietWindow{windowAround(t, -1, 20), windowAround(t, -1, 40)}
	for round := range 10 {
		var wg sync.WaitGroup
		for i := range windows {
			wg.Go(func() {
				if err := s.SetQuietWindow(ctx, a.person, &windows[i], rome); err != nil {
					t.Errorf("round %d save %d: %v", round, i, err)
				}
			})
		}
		wg.Wait()
		last, ok, err := s.QuietWindow(ctx, a.person)
		if err != nil || !ok {
			t.Fatalf("round %d: window %v, %v", round, ok, err)
		}
		want, _ := last.endIn(rome, time.Now())
		if got := notifyAfterOf(t, ctx, pool, held); !got.Equal(want) {
			t.Fatalf("round %d: the notice waits until %s, the last window %+v ends %s", round, got, last, want)
		}
	}
}
