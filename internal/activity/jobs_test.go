package activity

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/documents"
)

type fakeJobs struct {
	jobs     []documents.ActivityJob
	err      error
	gotID    string
	gotSince time.Time
}

func (f *fakeJobs) ListActivityDelegationJobs(_ context.Context, id string, since time.Time) ([]documents.ActivityJob, error) {
	f.gotID, f.gotSince = id, since
	return f.jobs, f.err
}

// workers is one job's rows as the store reads them, one per status.
func workers(key, title string, at time.Time, statuses ...string) []documents.ActivityJob {
	out := make([]documents.ActivityJob, len(statuses))
	for i, status := range statuses {
		out[i] = documents.ActivityJob{
			FanoutKey: key, Title: title, ConversationID: "conv-" + key,
			ChildID: fmt.Sprintf("%s-w%d", key, i+1), Status: status, CreatedAt: at,
		}
		if status != "queued" && status != "running" && status != "awaiting_input" {
			out[i].EndedAt = at.Add(time.Duration(i) * time.Minute)
		}
	}
	return out
}

func TestJobRows(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, loc)
	midnight := time.Date(2026, 12, 30, 0, 0, 0, 0, loc)
	cases := []struct {
		name     string
		statuses []string
		want     string
	}{
		{"one asks", []string{"running", "awaiting_input", "succeeded"}, "waiting"},
		{"one runs", []string{"succeeded", "running", "failed"}, "running"},
		{"one queued", []string{"canceled", "queued", "succeeded"}, "running"},
		{"one stopped", []string{"succeeded", "canceled", "failed"}, "stopped"},
		{"none made it", []string{"failed", "dead_letter", "failed"}, "failed"},
		{"one made it", []string{"succeeded", "failed", "dead_letter"}, "done"},
		{"all made it", []string{"succeeded"}, "done"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			jobs := &fakeJobs{jobs: workers("f-1", "Tre mini PC", midnight.Add(time.Hour), tc.statuses...)}
			r := readerAt(&fakeScheduler{}, loc, now)
			r.Jobs = jobs
			snap, err := r.Snapshot(context.Background(), "alice")
			if err != nil {
				t.Fatal(err)
			}
			if jobs.gotID != "alice" || !jobs.gotSince.Equal(midnight.AddDate(0, 0, -1)) {
				t.Fatalf("jobs asked %q since %v", jobs.gotID, jobs.gotSince)
			}
			rows := snap.Days[0].Rows
			if len(rows) != 1 {
				t.Fatalf("today's rows = %+v, want one for the whole job", rows)
			}
			row := rows[0]
			if row.Kind != "job" || row.ID != "f-1" || row.Title != "Tre mini PC" || row.Status != tc.want ||
				row.ConversationID != "conv-f-1" || len(row.Children) != len(tc.statuses) {
				t.Fatalf("row = %+v, want status %s", row, tc.want)
			}
			// Unfinished: the hour it began. Ended: the hour its last worker ended.
			at := midnight.Add(time.Hour)
			if tc.want == "done" || tc.want == "stopped" || tc.want == "failed" {
				at = at.Add(time.Duration(len(tc.statuses)-1) * time.Minute)
			}
			if !row.At.Equal(at) {
				t.Fatalf("at = %v, want %v", row.At, at)
			}
		})
	}
}

// An unfinished job stands under today however long ago it began; an ended one stands on the day
// it ended, whenever it began, newest first.
func TestJobRowsStandOnTheirDay(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, loc)
	midnight := time.Date(2026, 12, 30, 0, 0, 0, 0, loc)
	var all []documents.ActivityJob
	all = append(all, workers("f-old-running", "a", midnight.AddDate(0, 0, -5), "running")...)
	all = append(all, workers("f-y-waiting", "b", midnight.Add(-time.Hour), "awaiting_input")...)
	old := workers("f-old-ended-today", "c", midnight.AddDate(0, 0, -5), "succeeded", "succeeded")
	old[0].EndedAt, old[1].EndedAt = midnight.Add(3*time.Hour), midnight.AddDate(0, 0, -4)
	all = append(all, old...)
	crossed := workers("f-began-y-ended-today", "d", midnight.Add(-2*time.Hour), "succeeded")
	crossed[0].EndedAt = midnight.Add(time.Hour)
	all = append(all, crossed...)
	all = append(all, workers("f-y-done", "e", midnight.Add(-3*time.Hour), "succeeded")...)
	r := readerAt(&fakeScheduler{}, loc, now)
	r.Jobs = &fakeJobs{jobs: all}
	snap, err := r.Snapshot(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	ids := func(rows []Row) (out []string) {
		for _, row := range rows {
			out = append(out, row.ID)
		}
		return out
	}
	want := []string{"f-old-ended-today", "f-began-y-ended-today", "f-y-waiting", "f-old-running"}
	if got := ids(snap.Days[0].Rows); !slices.Equal(got, want) {
		t.Errorf("today = %v, want %v", got, want)
	}
	if got := ids(snap.Days[1].Rows); !slices.Equal(got, []string{"f-y-done"}) {
		t.Errorf("yesterday = %v", got)
	}
}

// The day's cap counts an unfinished job but never leaves it out, however old it sorts.
func TestTheDaysCapKeepsUnfinishedJobs(t *testing.T) {
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	rows := []Row{
		{Kind: "run", ID: "r1", At: at}, {Kind: "run", ID: "r2", At: at.Add(-time.Minute)},
		{Kind: "job", ID: "done", Status: "done", At: at.Add(-2 * time.Minute)},
		{Kind: "job", ID: "running", Status: "running", At: at.Add(-time.Hour)},
		{Kind: "job", ID: "waiting", Status: "waiting", At: at.Add(-2 * time.Hour)},
	}
	day := Assemble(Window{Date: "2026-12-30"}, rows, nil, 3)
	var got []string
	for _, row := range day.Rows {
		got = append(got, row.ID)
	}
	if !slices.Equal(got, []string{"r1", "running", "waiting"}) || day.Omitted != 2 {
		t.Fatalf("rows = %v omitted %d", got, day.Omitted)
	}
	if day := Assemble(Window{}, rows, nil, 1); len(day.Rows) != 2 || day.Omitted != 3 {
		t.Fatalf("more unfinished than the cap: %+v", day)
	}
}

func TestSnapshotFailsClosedOnJobsError(t *testing.T) {
	boom := errors.New("boom")
	r := readerAt(&fakeScheduler{}, rome(t), time.Now())
	r.Jobs = &fakeJobs{err: boom}
	if _, err := r.Snapshot(context.Background(), "alice"); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the jobs read's", err)
	}
}
