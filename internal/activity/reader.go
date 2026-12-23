package activity

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/mailalert"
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

// Mail is the mailalert store's two reads: the mail that reached the person, and the outage that
// stops the alerts working.
type Mail interface {
	AlertedBetween(ctx context.Context, identityID string, from, to time.Time) ([]mailalert.Alerted, error)
	Outage(ctx context.Context, identityID string) (mailalert.Outage, error)
}

// Reader builds a Snapshot. Zone is the person's own zone with its fallback; Now is the clock.
type Reader struct {
	Scheduler Scheduler
	Approvals Approvals
	Mail      Mail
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
	alerted, err := r.Mail.AlertedBetween(ctx, identityID, yesterday.From, today.To)
	if err != nil {
		return Snapshot{}, fmt.Errorf("activity mail alerts: %w", err)
	}
	outage, err := r.Mail.Outage(ctx, identityID)
	if err != nil {
		return Snapshot{}, fmt.Errorf("activity mail outage: %w", err)
	}
	yesterdayRuns, todayRuns := splitAt(runs, today.From, func(run cron.IdentityRun) time.Time { return run.StartedAt })
	yesterdayCards, todayCards := splitAt(decided, today.From, func(d toolapprovals.Decided) time.Time { return d.DecidedAt })
	yesterdayAlerts, todayAlerts := splitAt(alerted, today.From, func(a mailalert.Alerted) time.Time { return a.At })
	days := []Day{
		Assemble(today, append(CollapseRetries(todayRuns), alertRows(todayAlerts)...), approvalRows(todayCards), dayCap),
		Assemble(yesterday, append(CollapseRetries(yesterdayRuns), alertRows(yesterdayAlerts)...), approvalRows(yesterdayCards), dayCap),
	}
	// The outage stays out of the cap: an old one sorts last and would be the first row cut.
	if !outage.Since.IsZero() {
		down := outageRow(outage)
		day := &days[0]
		if down.At.Before(today.From) {
			day = &days[1]
		}
		day.Rows = insertNewestFirst(day.Rows, down)
	}
	if upcoming == nil {
		upcoming = []cron.Task{}
	}
	return Snapshot{TimeZone: loc.String(), Upcoming: upcoming, Days: days}, nil
}

// insertNewestFirst puts row in its place among rows, which are newest first: before the first
// older row, after any of the same time.
func insertNewestFirst(rows []Row, row Row) []Row {
	i := slices.IndexFunc(rows, func(have Row) bool { return have.At.Before(row.At) })
	if i < 0 {
		i = len(rows)
	}
	return slices.Insert(rows, i, row)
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
			Edits: d.Edits,
		})
	}
	return rows
}

func alertRows(alerted []mailalert.Alerted) []Row {
	rows := make([]Row, 0, len(alerted))
	for _, a := range alerted {
		rows = append(rows, Row{
			At: a.At, Kind: "mail_alert", ID: fmt.Sprintf("mail-alert-%d", a.Ref),
			From: a.From, Subject: a.Subject, NotUseful: a.NotUseful,
		})
	}
	return rows
}

// outageRow is the open outage at its start. An outage older than yesterday is placed in yesterday
// by the caller, the day the snapshot can show, so a long one is still said; the cockpit then says
// its day too.
func outageRow(o mailalert.Outage) Row {
	return Row{At: o.Since, Kind: "mail_alert_down", ID: "mail-alert-down", Cause: o.Cause}
}
