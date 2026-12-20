package activity

import (
	"fmt"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/cron"
)

func rome(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	return loc
}

func TestDaysEuropeRome(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, loc)
	today, yesterday := Days(now, loc)
	if today.Date != "2026-12-20" || !today.From.Equal(time.Date(2026, 12, 20, 0, 0, 0, 0, loc)) || !today.To.Equal(now) {
		t.Errorf("today = %+v", today)
	}
	if yesterday.Date != "2026-12-19" || !yesterday.From.Equal(time.Date(2026, 12, 19, 0, 0, 0, 0, loc)) || !yesterday.To.Equal(today.From) {
		t.Errorf("yesterday = %+v", yesterday)
	}
}

func TestDaysSpringForward(t *testing.T) {
	loc := rome(t)
	_, yesterday := Days(time.Date(2026, 3, 30, 9, 0, 0, 0, loc), loc)
	if yesterday.Date != "2026-03-29" || yesterday.To.Sub(yesterday.From) != 23*time.Hour {
		t.Errorf("yesterday = %+v (%v), want 2026-03-29 and 23h", yesterday, yesterday.To.Sub(yesterday.From))
	}
}

func TestDaysFallBack(t *testing.T) {
	loc := rome(t)
	_, yesterday := Days(time.Date(2026, 10, 26, 9, 0, 0, 0, loc), loc)
	if yesterday.Date != "2026-10-25" || yesterday.To.Sub(yesterday.From) != 25*time.Hour {
		t.Errorf("yesterday = %+v (%v), want 2026-10-25 and 25h", yesterday, yesterday.To.Sub(yesterday.From))
	}
}

func TestDaysFromAnotherZoneInstant(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 19, 23, 30, 0, 0, time.UTC)
	today, _ := Days(now, loc)
	if today.Date != "2026-12-20" {
		t.Errorf("23:30 UTC is already the 20th in Rome, got %s", today.Date)
	}
}

func plainRun(task, status, errText string, at time.Time) cron.Run {
	return cron.Run{
		ID:     fmt.Sprintf("%s-%s", task, at.Format("1504")),
		TaskID: task, Status: status, LastError: errText, StartedAt: at, Summary: "s",
	}
}

func run(task, status, errText string, at time.Time) cron.IdentityRun {
	return cron.IdentityRun{
		Run:      plainRun(task, status, errText, at),
		TaskKind: cron.KindAgentJob, OriginConversationID: "conv-" + task,
	}
}

func TestCollapseRetriesMergesConsecutiveFailures(t *testing.T) {
	base := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	rows := CollapseRetries([]cron.IdentityRun{
		run("T", "failed", "e1", base),
		run("T", "failed", "e2", base.Add(5*time.Minute)),
		run("T", "failed", "e3", base.Add(10*time.Minute)),
	})
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1: %+v", len(rows), rows)
	}
	if !rows[0].At.Equal(base) || rows[0].LastError != "e3" || rows[0].Attempts != 3 || rows[0].Kind != "run" || rows[0].ConversationID != "conv-T" {
		t.Errorf("row = %+v", rows[0])
	}
}

func TestCollapseRetriesSplitBySuccess(t *testing.T) {
	base := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	rows := CollapseRetries([]cron.IdentityRun{
		run("T", "failed", "e1", base),
		run("T", "completed", "", base.Add(time.Minute)),
		run("T", "failed", "e2", base.Add(2*time.Minute)),
	})
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3: %+v", len(rows), rows)
	}
	for _, r := range rows {
		if r.Attempts != 1 {
			t.Errorf("attempts = %d, want 1: %+v", r.Attempts, r)
		}
	}
}

func TestCollapseRetriesKeepsTasksApart(t *testing.T) {
	base := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	rows := CollapseRetries([]cron.IdentityRun{
		run("T1", "failed", "a", base),
		run("T2", "failed", "b", base.Add(time.Minute)),
		run("T1", "failed", "c", base.Add(2*time.Minute)),
		run("T2", "failed", "d", base.Add(3*time.Minute)),
	})
	if len(rows) != 2 || rows[0].Attempts != 2 || rows[1].Attempts != 2 {
		t.Fatalf("rows = %+v, want two rows of 2 attempts", rows)
	}
}

// A deleted one-shot's runs keep its task id (0189), and collapse like any task's. A run with no task
// id, one whose task went under 0184, cannot be told from another one-shot's: two such failures are
// two rows, not one retry streak.
func TestCollapseRetriesKeepsOrphansApart(t *testing.T) {
	base := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	rows := CollapseRetries([]cron.IdentityRun{
		run("", "failed", "a", base),
		run("", "failed", "b", base.Add(time.Minute)),
	})
	if len(rows) != 2 || rows[0].Attempts != 1 || rows[1].Attempts != 1 {
		t.Fatalf("rows = %+v, want two rows of their own", rows)
	}
}

func TestCollapseRetriesRunningAndRecovery(t *testing.T) {
	base := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	rows := CollapseRetries([]cron.IdentityRun{
		run("T", "running", "", base),
		run("T", "running", "", base.Add(time.Minute)),
		run("T", "unknown_recovery", "", base.Add(2*time.Minute)),
		run("T", "unknown_recovery", "", base.Add(3*time.Minute)),
	})
	if len(rows) != 4 {
		t.Fatalf("got %d rows, want 4 of their own: %+v", len(rows), rows)
	}
}

func TestCollapseRetriesEmptyIsNotNil(t *testing.T) {
	if rows := CollapseRetries(nil); rows == nil || len(rows) != 0 {
		t.Errorf("rows = %#v, want an empty non-nil slice", rows)
	}
}

func TestAssembleNewestFirstAndCap(t *testing.T) {
	base := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	rows := make([]Row, 60)
	for i := range rows {
		rows[i] = Row{At: base.Add(time.Duration(i) * time.Minute), Kind: "run"}
	}
	day := Assemble(Window{Date: "2026-12-20"}, rows, nil, 50)
	if day.Date != "2026-12-20" || len(day.Rows) != 50 || day.Omitted != 10 {
		t.Fatalf("day = %d rows, omitted %d", len(day.Rows), day.Omitted)
	}
	if !day.Rows[0].At.Equal(base.Add(59*time.Minute)) || !day.Rows[49].At.Equal(base.Add(10*time.Minute)) {
		t.Errorf("not the newest 50 in descending order: %v .. %v", day.Rows[0].At, day.Rows[49].At)
	}
}

// Approvals have a cap of their own: 51 decided cards and 3 runs give 50 approvals, one left
// out, and every run.
func TestAssembleCapsApprovalsApart(t *testing.T) {
	base := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	approvals := make([]Row, 51)
	for i := range approvals {
		approvals[i] = Row{At: base.Add(time.Duration(i) * time.Minute), Kind: "approval"}
	}
	runs := []Row{{At: base, Kind: "run"}, {At: base, Kind: "run"}, {At: base, Kind: "run"}}
	day := Assemble(Window{Date: "2026-12-20"}, runs, approvals, 50)
	if len(day.Approvals) != 50 || day.ApprovalsOmitted != 1 || len(day.Rows) != 3 || day.Omitted != 0 {
		t.Fatalf("day = %d approvals (+%d), %d rows (+%d)", len(day.Approvals), day.ApprovalsOmitted, len(day.Rows), day.Omitted)
	}
	if !day.Approvals[0].At.Equal(base.Add(50 * time.Minute)) {
		t.Errorf("approvals not newest first: %v", day.Approvals[0].At)
	}
}

func TestAssembleEmptyDayHasEmptyRows(t *testing.T) {
	day := Assemble(Window{Date: "d"}, nil, nil, 50)
	if day.Rows == nil || len(day.Rows) != 0 || day.Omitted != 0 || day.Approvals == nil || len(day.Approvals) != 0 {
		t.Errorf("day = %#v", day)
	}
}

// A collapsed streak keeps its first run's id, so the cockpit's key for the row does not move as
// retries land.
func TestCollapseRetriesRowIDIsTheFirstRun(t *testing.T) {
	base := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	first := run("T", "failed", "e1", base)
	rows := CollapseRetries([]cron.IdentityRun{first, run("T", "failed", "e2", base.Add(time.Minute))})
	if len(rows) != 1 || rows[0].ID != first.ID {
		t.Fatalf("rows = %+v, want one row with id %q", rows, first.ID)
	}
}
