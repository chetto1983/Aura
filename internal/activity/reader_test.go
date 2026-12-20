package activity

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/mailalert"
	"github.com/chetto1983/aura/internal/toolapprovals"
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

type fakeApprovals struct {
	decided []toolapprovals.Decided
	err     error
	gotID   string
	gotFrom time.Time
	gotTo   time.Time
}

func (f *fakeApprovals) DecidedBetween(_ context.Context, id string, from, to time.Time) ([]toolapprovals.Decided, error) {
	f.gotID, f.gotFrom, f.gotTo = id, from, to
	return f.decided, f.err
}

type fakeMail struct {
	alerts []mailalert.Alerted
	outage mailalert.Outage
	err    error
	gotID  string
}

func (f *fakeMail) AlertedBetween(_ context.Context, id string, _, _ time.Time) ([]mailalert.Alerted, error) {
	f.gotID = id
	return f.alerts, f.err
}

func (f *fakeMail) Outage(context.Context, string) (mailalert.Outage, error) {
	return f.outage, f.err
}

func readerAt(sched *fakeScheduler, loc *time.Location, now time.Time) Reader {
	return Reader{
		Scheduler: sched,
		Approvals: &fakeApprovals{},
		Mail:      &fakeMail{},
		Zone:      func(context.Context, string) *time.Location { return loc },
		Now:       func() time.Time { return now },
	}
}

func TestSnapshotPlacesDecidedApprovalsInTheirDay(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, loc)
	midnight := time.Date(2026, 12, 20, 0, 0, 0, 0, loc)
	approvals := &fakeApprovals{decided: []toolapprovals.Decided{
		{ID: "a-yesterday", ConversationID: "c1", ToolName: "mail_send", Brief: "invio mail", Status: toolapprovals.StatusExpired, DecidedAt: midnight.Add(-time.Minute)},
		{ID: "a-midnight", ConversationID: "c2", ToolName: "mail_send", Status: toolapprovals.StatusDone, Scope: "always", DecidedAt: midnight,
			Title: "Send a message", Recipients: "me@example.com"},
	}}
	sched := &fakeScheduler{runs: []cron.IdentityRun{run("T", "completed", "", midnight.Add(time.Hour))}}
	r := readerAt(sched, loc, now)
	r.Approvals = approvals
	snap, err := r.Snapshot(context.Background(), "alice")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if approvals.gotID != "alice" || !approvals.gotFrom.Equal(midnight.AddDate(0, 0, -1)) || !approvals.gotTo.Equal(now) {
		t.Errorf("approvals asked %q [%v, %v)", approvals.gotID, approvals.gotFrom, approvals.gotTo)
	}
	if rows := snap.Days[0].Rows; len(rows) != 1 || rows[0].Kind != "run" {
		t.Fatalf("today's rows = %+v, want the run alone: approvals have their own list", rows)
	}
	if rows := snap.Days[1].Rows; len(rows) != 0 {
		t.Fatalf("yesterday's rows = %+v, want none", rows)
	}
	today, yesterday := snap.Days[0].Approvals, snap.Days[1].Approvals
	want := Row{At: midnight, Kind: "approval", ID: "a-midnight", Status: "done", Scope: "always", ToolName: "mail_send", ConversationID: "c2",
		Title: "Send a message", Recipients: "me@example.com"}
	if len(today) != 1 || !reflect.DeepEqual(today[0], want) {
		t.Errorf("today's approvals = %+v, want [%+v] (decided at local midnight)", today, want)
	}
	if len(yesterday) != 1 || yesterday[0].ID != "a-yesterday" || yesterday[0].Brief != "invio mail" || yesterday[0].Status != "expired" {
		t.Errorf("yesterday's approvals = %+v, want the expired approval", yesterday)
	}
}

// A busy day caps its runs and its approvals each at 50, with its own count of the rest.
func TestSnapshotCapsRunsAndApprovalsApart(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, loc)
	midnight := time.Date(2026, 12, 20, 0, 0, 0, 0, loc)
	sched := &fakeScheduler{}
	approvals := &fakeApprovals{}
	for i := range 51 {
		at := midnight.Add(time.Duration(i) * time.Minute)
		sched.runs = append(sched.runs, run(fmt.Sprintf("T%d", i), "completed", "", at))
		approvals.decided = append(approvals.decided, toolapprovals.Decided{
			ID: fmt.Sprintf("a%d", i), ToolName: "mail_send", Status: toolapprovals.StatusDeclined, DecidedAt: at,
		})
	}
	sched.runs = append(sched.runs, run("T51", "completed", "", midnight.Add(time.Hour)))
	r := readerAt(sched, loc, now)
	r.Approvals = approvals
	snap, err := r.Snapshot(context.Background(), "alice")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	today := snap.Days[0]
	if len(today.Rows) != 50 || today.Omitted != 2 || len(today.Approvals) != 50 || today.ApprovalsOmitted != 1 {
		t.Fatalf("today = %d rows (+%d), %d approvals (+%d); want 50 (+2) and 50 (+1)",
			len(today.Rows), today.Omitted, len(today.Approvals), today.ApprovalsOmitted)
	}
	for _, row := range today.Rows {
		if row.Kind != "run" {
			t.Fatalf("an approval among the runs: %+v", row)
		}
	}
}

func TestSnapshotFailsClosedOnApprovalsError(t *testing.T) {
	loc := rome(t)
	boom := errors.New("boom")
	r := readerAt(&fakeScheduler{}, loc, time.Now())
	r.Approvals = &fakeApprovals{err: boom}
	snap, err := r.Snapshot(context.Background(), "alice")
	if !errors.Is(err, boom) || len(snap.Days) != 0 {
		t.Errorf("snapshot = %+v, err = %v; want the error and no partial body", snap, err)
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

// A done card whose call failed says so, and one that ran clean does not; only a done card can
// hold the flag (0188's CHECK). The card's own arguments ride along for "Dettagli".
func TestSnapshotCarriesAFailedCallAndItsDetails(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, loc)
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, loc)
	details := "to: me@example.com\nbody: ciao\n  a presto"
	approvals := &fakeApprovals{decided: []toolapprovals.Decided{
		{ID: "failed", Status: toolapprovals.StatusDone, Scope: "once", Failed: true, Details: details, OmittedChars: 120, OmittedArgs: 1, DecidedAt: at},
		{ID: "ran", Status: toolapprovals.StatusDone, Scope: "once", DecidedAt: at.Add(time.Minute)},
	}}
	r := readerAt(&fakeScheduler{}, loc, now)
	r.Approvals = approvals
	snap, err := r.Snapshot(context.Background(), "alice")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	failed := map[string]bool{}
	for _, row := range snap.Days[0].Approvals {
		failed[row.ID] = row.Failed
		if row.ID == "failed" && (row.Details != details || row.OmittedChars != 120 || row.OmittedArgs != 1) {
			t.Errorf("details = %q, cut %d chars and %d args; want the card's arguments as stored, cut 120 and 1",
				row.Details, row.OmittedChars, row.OmittedArgs)
		}
	}
	if want := map[string]bool{"failed": true, "ran": false}; !reflect.DeepEqual(failed, want) {
		t.Errorf("failed by card = %v, want %v", failed, want)
	}
}

// The outage is never cut by the day's cap, even when it is the day's oldest row: it sits in its
// place among the rows the cap keeps, and the count of the rest leaves it out.
func TestSnapshotNeverCapsTheOutage(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, loc)
	since := time.Date(2026, 12, 20, 0, 30, 0, 0, loc)
	for _, tc := range []struct{ runs, omitted int }{{50, 0}, {51, 1}} {
		sched := &fakeScheduler{}
		for i := range tc.runs {
			sched.runs = append(sched.runs, run(fmt.Sprintf("T%d", i), "completed", "", since.Add(time.Duration(i+1)*time.Minute)))
		}
		r := readerAt(sched, loc, now)
		r.Mail = &fakeMail{outage: mailalert.Outage{Since: since, Cause: "mail"}}
		snap, err := r.Snapshot(context.Background(), "alice")
		if err != nil {
			t.Fatalf("Snapshot: %v", err)
		}
		rows := snap.Days[0].Rows
		if len(rows) != 51 || snap.Days[0].Omitted != tc.omitted || rows[50].Kind != "mail_alert_down" {
			t.Errorf("%d runs: %d rows (+%d), last %+v; want 50 runs, then the outage, (+%d)",
				tc.runs, len(rows), snap.Days[0].Omitted, rows[len(rows)-1], tc.omitted)
		}
	}
}

// A mail alert is a row at its judged time, in its day; an outage is one row in the day it began,
// or in yesterday when it began before, so an old one is never lost; the person's own ledger is
// what is read.
func TestSnapshotPlacesMailAlertsAndTheOutage(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, loc)
	midnight := time.Date(2026, 12, 20, 0, 0, 0, 0, loc)
	mail := &fakeMail{
		alerts: []mailalert.Alerted{
			{Ref: 7, From: "ada@example.com", Subject: "Contratto", At: midnight},
			{Ref: 6, From: "bob@example.com", Subject: "Fattura", NotUseful: true, At: midnight.Add(-time.Minute)},
		},
		outage: mailalert.Outage{Since: midnight.AddDate(0, 0, -5), Cause: "model"},
	}
	r := readerAt(&fakeScheduler{}, loc, now)
	r.Mail = mail
	snap, err := r.Snapshot(context.Background(), "alice")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if mail.gotID != "alice" {
		t.Errorf("mail asked for %q", mail.gotID)
	}
	wantToday := Row{At: midnight, Kind: "mail_alert", ID: "mail-alert-7", From: "ada@example.com", Subject: "Contratto"}
	if rows := snap.Days[0].Rows; len(rows) != 1 || !reflect.DeepEqual(rows[0], wantToday) {
		t.Errorf("today = %+v, want [%+v]", rows, wantToday)
	}
	rows := snap.Days[1].Rows
	if len(rows) != 2 || rows[0].Kind != "mail_alert" || !rows[0].NotUseful || rows[1].Kind != "mail_alert_down" ||
		rows[1].Cause != "model" || !rows[1].At.Equal(midnight.AddDate(0, 0, -5)) {
		t.Errorf("yesterday = %+v, want the alert and, older, the outage", rows)
	}
}

func TestSnapshotOutageToday(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, loc)
	since := time.Date(2026, 12, 20, 9, 40, 0, 0, loc)
	r := readerAt(&fakeScheduler{}, loc, now)
	r.Mail = &fakeMail{outage: mailalert.Outage{Since: since}}
	snap, err := r.Snapshot(context.Background(), "alice")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if rows := snap.Days[0].Rows; len(rows) != 1 || rows[0].Kind != "mail_alert_down" || rows[0].Cause != "" || !rows[0].At.Equal(since) {
		t.Errorf("today = %+v, want the outage with no cause", rows)
	}
	if len(snap.Days[1].Rows) != 0 {
		t.Errorf("yesterday = %+v, want none", snap.Days[1].Rows)
	}
}

func TestSnapshotFailsClosedOnMailError(t *testing.T) {
	boom := errors.New("boom")
	r := readerAt(&fakeScheduler{}, rome(t), time.Now())
	r.Mail = &fakeMail{err: boom}
	snap, err := r.Snapshot(context.Background(), "alice")
	if !errors.Is(err, boom) || len(snap.Days) != 0 {
		t.Errorf("snapshot = %+v, err = %v; want the error and no partial body", snap, err)
	}
}
