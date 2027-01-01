package activity

import (
	"context"
	"fmt"
	"time"

	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/documents"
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

// Jobs is the ingestion-job store's read of the background jobs.
type Jobs interface {
	ListActivityDelegationJobs(ctx context.Context, identityID string, since time.Time) ([]documents.ActivityJob, error)
}

// Reader builds a Snapshot. Zone is the person's own zone with its fallback; Now is the clock.
type Reader struct {
	Scheduler Scheduler
	Approvals Approvals
	Jobs      Jobs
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
	runs, err := r.Scheduler.ListRunsForIdentity(ctx, identityID, yesterday.From, today.To)
	if err != nil {
		return Snapshot{}, fmt.Errorf("activity runs: %w", err)
	}
	decided, err := r.Approvals.DecidedBetween(ctx, identityID, yesterday.From, today.To)
	if err != nil {
		return Snapshot{}, fmt.Errorf("activity approvals: %w", err)
	}
	workers, err := r.Jobs.ListActivityDelegationJobs(ctx, identityID, yesterday.From)
	if err != nil {
		return Snapshot{}, fmt.Errorf("activity jobs: %w", err)
	}
	// An unfinished job stands under today, however long ago it began.
	unfinished, ended := jobRows(workers)
	yesterdayJobs, todayJobs := splitAt(ended, today.From, func(row Row) time.Time { return row.At })
	todayJobs = append(todayJobs, unfinished...)
	yesterdayRuns, todayRuns := splitAt(runs, today.From, func(run cron.IdentityRun) time.Time { return run.StartedAt })
	yesterdayCards, todayCards := splitAt(decided, today.From, func(d toolapprovals.Decided) time.Time { return d.DecidedAt })
	days := []Day{
		Assemble(today, append(CollapseRetries(todayRuns), todayJobs...), approvalRows(todayCards), dayCap),
		Assemble(yesterday, append(CollapseRetries(yesterdayRuns), yesterdayJobs...), approvalRows(yesterdayCards), dayCap),
	}
	if upcoming == nil {
		upcoming = []cron.Task{}
	}
	return Snapshot{TimeZone: loc.String(), Upcoming: upcoming, Days: days}, nil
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

// approvalRows are the decided cards as rows. Failed is set only on a done card: 0188's CHECK
// refuses it anywhere else.
func approvalRows(decided []toolapprovals.Decided) []Row {
	rows := make([]Row, 0, len(decided))
	for _, d := range decided {
		rows = append(rows, Row{
			At: d.DecidedAt, Kind: "approval", ID: d.ID, Status: string(d.Status), Scope: d.Scope,
			Brief: d.Brief, ToolName: d.ToolName, ConversationID: d.ConversationID, Title: d.Title, Recipients: d.Recipients,
			Details: d.Details, OmittedChars: d.OmittedChars, OmittedArgs: d.OmittedArgs, Failed: d.Failed,
			Edits: d.Edits, Files: d.Files,
		})
	}
	return rows
}
