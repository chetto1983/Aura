// Package activity assembles what the cockpit's Activity panel shows: the tasks Aura will run
// next and what it did on its own today and yesterday, in the person's own days.
package activity

import (
	"sort"
	"time"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/cron"
)

const dateLayout = "2006-01-02"

// Window is one local day: Date is its calendar day in the person's zone, [From, To) its span.
// Today's To is now, not the next midnight.
type Window struct {
	Date     string
	From, To time.Time
}

// Days returns today and yesterday in loc. Built from calendar dates, not 24-hour steps, so the
// day of a clock change is 23 or 25 hours long.
func Days(now time.Time, loc *time.Location) (today, yesterday Window) {
	local := now.In(loc)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	before := time.Date(local.Year(), local.Month(), local.Day()-1, 0, 0, 0, 0, loc)
	return Window{Date: midnight.Format(dateLayout), From: midnight, To: now},
		Window{Date: before.Format(dateLayout), From: before, To: midnight}
}

// Row is one thing that happened. Kind is "run", "approval" or "job"; the fields in use depend on it.
// ID is the run's or the card's own id, or the job's fan-out key: the row's stable key.
type Row struct {
	At                                     time.Time
	Kind, ID                               string
	TaskKind                               string
	TaskPayload                            []byte
	Status, Summary, LastError             string
	Attempts, OmittedChars, OmittedArgs    int
	ConversationID, Scope, Brief, ToolName string
	Title, Recipients, Details             string
	Failed                                 bool
	// Edits is what the operator changed in the message of an approval before accepting it.
	Edits []approvaltext.FieldValue
	// Files are what the card of an approval showed of the files its call sent.
	Files []approvaltext.CardFile
	// Children are a job's worker ids, for reading their steps and stopping them.
	Children []string
}

// CollapseRetries turns runs, oldest first, into rows. Consecutive failures of one task become
// one row at the first failure's time with the last error and the count: a retry storm is one
// line, not forty. Any other run of that task, a success included, closes the streak. A deleted
// one-shot's runs keep its task id (0189), so its retries collapse too; a run with no task id, one
// orphaned under 0184, cannot be told from another one-shot's and stays its own row.
func CollapseRetries(runs []cron.IdentityRun) []Row {
	rows := make([]Row, 0, len(runs))
	open := map[string]int{}
	for _, r := range runs {
		if i, ok := open[r.TaskID]; ok && r.Status == statusFailed {
			rows[i].LastError = r.LastError
			rows[i].Attempts++
			continue
		}
		delete(open, r.TaskID)
		rows = append(rows, runRow(r))
		if r.Status == statusFailed && r.TaskID != "" {
			open[r.TaskID] = len(rows) - 1
		}
	}
	return rows
}

const statusFailed = "failed"

func runRow(r cron.IdentityRun) Row {
	return Row{
		At: r.StartedAt, Kind: "run", ID: r.ID, TaskKind: string(r.TaskKind), TaskPayload: r.TaskPayload,
		Status: r.Status, Summary: r.Summary, LastError: r.LastError, Attempts: 1, ConversationID: r.OriginConversationID,
	}
}

// Day is one window's rows and its decided approvals, each list newest first, with how many its
// cap left out. The panel shows the two lists in two tabs.
type Day struct {
	Date             string
	Rows             []Row
	Omitted          int
	Approvals        []Row
	ApprovalsOmitted int
}

// Assemble orders a window's rows and approvals newest first and keeps the first limit of each. An
// unfinished job counts towards the limit and is kept wherever it sorts.
func Assemble(w Window, rows, approvals []Row, limit int) Day {
	day := Day{Date: w.Date}
	day.Rows, day.Omitted = newestFirst(rows, limit)
	day.Approvals, day.ApprovalsOmitted = newestFirst(approvals, limit)
	return day
}

func newestFirst(rows []Row, limit int) ([]Row, int) {
	sorted := append([]Row{}, rows...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At.After(sorted[j].At) })
	room := limit
	for _, row := range sorted {
		if row.unfinished() {
			room--
		}
	}
	kept := make([]Row, 0, min(len(sorted), limit))
	for _, row := range sorted {
		switch {
		case row.unfinished():
		case room > 0:
			room--
		default:
			continue
		}
		kept = append(kept, row)
	}
	return kept, len(sorted) - len(kept)
}

// Snapshot is everything the panel shows, for one identity.
type Snapshot struct {
	TimeZone string
	Upcoming []cron.Task
	Days     []Day
}
