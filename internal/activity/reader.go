package activity

import (
	"context"
	"fmt"
	"time"

	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/toolapprovals"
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

// Approvals is the toolapprovals.Store's read of the cards the person decided.
type Approvals interface {
	DecidedBetween(ctx context.Context, identityID string, from, to time.Time) ([]toolapprovals.Decided, error)
}

// Reader builds a Snapshot. Zone is the person's own zone with its fallback; Now is the clock.
type Reader struct {
	Scheduler Scheduler
	Approvals Approvals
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
	decided, err := r.Approvals.DecidedBetween(ctx, identityID, yesterday.From, now)
	if err != nil {
		return Snapshot{}, fmt.Errorf("activity approvals: %w", err)
	}
	yesterdayRuns, todayRuns := splitAt(runs, today.From, func(run cron.IdentityRun) time.Time { return run.StartedAt })
	yesterdayCards, todayCards := splitAt(decided, today.From, func(d toolapprovals.Decided) time.Time { return d.DecidedAt })
	if upcoming == nil {
		upcoming = []cron.Task{}
	}
	return Snapshot{
		TimeZone: loc.String(),
		Upcoming: upcoming,
		Days: []Day{
			Assemble(today, CollapseRetries(todayRuns), approvalRows(todayCards), dayCap),
			Assemble(yesterday, CollapseRetries(yesterdayRuns), approvalRows(yesterdayCards), dayCap),
		},
	}, nil
}

// splitAt parts items at a boundary: an item exactly at it belongs to the later part, so a fact at
// local midnight is today's.
func splitAt[T any](items []T, boundary time.Time, at func(T) time.Time) (before, after []T) {
	for _, item := range items {
		if at(item).Before(boundary) {
			before = append(before, item)
		} else {
			after = append(after, item)
		}
	}
	return before, after
}

// approvalRows are the decided cards as rows. Only a call that ran to done can have failed: the
// panel never says "non riuscita" of a card that did not run, whatever the record holds.
func approvalRows(decided []toolapprovals.Decided) []Row {
	rows := make([]Row, 0, len(decided))
	for _, d := range decided {
		rows = append(rows, Row{
			At: d.DecidedAt, Kind: "approval", ID: d.ID, Status: string(d.Status), Scope: d.Scope,
			Brief: d.Brief, ToolName: d.ToolName, ConversationID: d.ConversationID, Title: d.Title, Recipients: d.Recipients,
			Details: d.Details, Failed: d.Failed && d.Status == toolapprovals.StatusDone,
		})
	}
	return rows
}
