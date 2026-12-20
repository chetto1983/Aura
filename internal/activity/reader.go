package activity

import (
	"context"
	"fmt"
	"time"

	"github.com/chetto1983/aura/internal/cron"
)

const (
	upcomingLimit = 5
	dayCap        = 50
)

// Scheduler is the cron.Store's two reads the panel needs.
type Scheduler interface {
	ListUpcomingForIdentity(ctx context.Context, identityID string, limit int) ([]cron.Task, error)
	ListRunsForIdentity(ctx context.Context, identityID string, from, to time.Time) ([]cron.IdentityRun, error)
}

// Reader builds a Snapshot. Zone is the person's own zone with its fallback; Now is the clock.
type Reader struct {
	Scheduler Scheduler
	Zone      func(ctx context.Context, identityID string) *time.Location
	Now       func() time.Time
}

// Snapshot reads one identity's activity. Any read that fails fails the whole snapshot: a panel
// that silently omits a failed section would read as "nothing happened".
func (r Reader) Snapshot(ctx context.Context, identityID string) (Snapshot, error) {
	now := r.Now()
	loc := r.Zone(ctx, identityID)
	today, yesterday := Days(now, loc)

	upcoming, err := r.Scheduler.ListUpcomingForIdentity(ctx, identityID, upcomingLimit)
	if err != nil {
		return Snapshot{}, fmt.Errorf("activity upcoming: %w", err)
	}
	runs, err := r.Scheduler.ListRunsForIdentity(ctx, identityID, yesterday.From, now)
	if err != nil {
		return Snapshot{}, fmt.Errorf("activity runs: %w", err)
	}
	var todayRuns, yesterdayRuns []cron.IdentityRun
	for _, run := range runs {
		if run.StartedAt.Before(today.From) {
			yesterdayRuns = append(yesterdayRuns, run)
		} else {
			todayRuns = append(todayRuns, run)
		}
	}
	if upcoming == nil {
		upcoming = []cron.Task{}
	}
	return Snapshot{
		TimeZone: loc.String(),
		Upcoming: upcoming,
		Days: []Day{
			Assemble(today, CollapseRetries(todayRuns), dayCap),
			Assemble(yesterday, CollapseRetries(yesterdayRuns), dayCap),
		},
	}, nil
}
