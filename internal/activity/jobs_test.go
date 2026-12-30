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
				row.ConversationID != "conv-f-1" || !row.At.Equal(midnight.Add(time.Hour)) || len(row.Children) != len(tc.statuses) {
				t.Fatalf("row = %+v, want status %s", row, tc.want)
			}
		})
	}
}

// An unfinished job stands under today however long ago it began; a finished one stands on the day
// it began, among that day's rows, newest first.
func TestJobRowsStandOnTheirDay(t *testing.T) {
	loc := rome(t)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, loc)
	midnight := time.Date(2026, 12, 30, 0, 0, 0, 0, loc)
	var all []documents.ActivityJob
	all = append(all, workers("f-old-running", "a", midnight.AddDate(0, 0, -5), "running")...)
	all = append(all, workers("f-y-waiting", "b", midnight.Add(-time.Hour), "awaiting_input")...)
	all = append(all, workers("f-y-done", "c", midnight.Add(-2*time.Hour), "succeeded")...)
	all = append(all, workers("f-today-done", "d", midnight.Add(2*time.Hour), "succeeded", "succeeded")...)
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
	if got := ids(snap.Days[0].Rows); !slices.Equal(got, []string{"f-today-done", "f-y-waiting", "f-old-running"}) {
		t.Errorf("today = %v", got)
	}
	if got := ids(snap.Days[1].Rows); !slices.Equal(got, []string{"f-y-done"}) {
		t.Errorf("yesterday = %v", got)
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
