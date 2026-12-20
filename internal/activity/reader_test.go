package activity

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/cron"
)

type fakeScheduler struct {
	upcoming []cron.Task
	runs     []cron.IdentityRun
	err      error
	gotID    string
	gotFrom  time.Time
	gotTo    time.Time
}

func (f *fakeScheduler) ListUpcomingForIdentity(_ context.Context, id string, _ int) ([]cron.Task, error) {
	f.gotID = id
	return f.upcoming, f.err
}

func (f *fakeScheduler) ListRunsForIdentity(_ context.Context, _ string, from, to time.Time) ([]cron.IdentityRun, error) {
	f.gotFrom, f.gotTo = from, to
	return f.runs, f.err
}

func readerAt(sched *fakeScheduler, loc *time.Location, now time.Time) Reader {
	return Reader{
		Scheduler: sched,
		Zone:      func(context.Context, string) *time.Location { return loc },
		Now:       func() time.Time { return now },
	}
}

func TestSnapshotSplitsRunsByLocalDay(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, loc)
	midnight := time.Date(2026, 12, 20, 0, 0, 0, 0, loc)
	sched := &fakeScheduler{runs: []cron.IdentityRun{
		run("T", "completed", "", midnight.Add(-time.Minute)),
		run("T", "completed", "", midnight),
	}}
	snap, err := readerAt(sched, loc, now).Snapshot(context.Background(), "alice")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if sched.gotID != "alice" || !sched.gotFrom.Equal(midnight.AddDate(0, 0, -1)) || !sched.gotTo.Equal(now) {
		t.Errorf("asked %q [%v, %v)", sched.gotID, sched.gotFrom, sched.gotTo)
	}
	if snap.TimeZone != "Europe/Rome" || len(snap.Days) != 2 || snap.Days[0].Date != "2026-12-20" || snap.Days[1].Date != "2026-12-19" {
		t.Fatalf("snapshot = %+v", snap)
	}
	if len(snap.Days[0].Rows) != 1 || len(snap.Days[1].Rows) != 1 {
		t.Errorf("a run exactly at local midnight belongs to today: today %d, yesterday %d", len(snap.Days[0].Rows), len(snap.Days[1].Rows))
	}
	if snap.Upcoming == nil {
		t.Error("upcoming must be an empty slice, not nil")
	}
}

func TestSnapshotNothingScheduled(t *testing.T) {
	loc := rome(t)
	snap, err := readerAt(&fakeScheduler{}, loc, time.Date(2026, 12, 20, 10, 0, 0, 0, loc)).Snapshot(context.Background(), "alice")
	if err != nil || len(snap.Days) != 2 || snap.Days[0].Rows == nil || snap.Days[1].Rows == nil || snap.Upcoming == nil {
		t.Fatalf("snapshot = %#v, %v", snap, err)
	}
}

func TestSnapshotFailsClosedOnStoreError(t *testing.T) {
	loc := rome(t)
	boom := errors.New("boom")
	snap, err := readerAt(&fakeScheduler{err: boom}, loc, time.Now()).Snapshot(context.Background(), "alice")
	if !errors.Is(err, boom) || len(snap.Days) != 0 {
		t.Errorf("snapshot = %+v, err = %v; want the error and no partial body", snap, err)
	}
}
