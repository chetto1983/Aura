package activity

import (
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/documents"
)

// jobRows makes one row of each background job: a job is one swarm_spawn call, whatever its
// number of workers. An unfinished job's row is at the hour it began, an ended one's at the hour
// its last worker ended.
func jobRows(workers []documents.ActivityJob) (unfinished, ended []Row) {
	var rows []Row
	statuses := map[string][]string{}
	ends := map[string]time.Time{}
	index := map[string]int{}
	for _, w := range workers {
		i, seen := index[w.FanoutKey]
		if !seen {
			i = len(rows)
			index[w.FanoutKey] = i
			rows = append(rows, Row{
				At: w.CreatedAt, Kind: kindJob, ID: w.FanoutKey, Title: w.Title, ConversationID: w.ConversationID,
			})
		}
		rows[i].Children = append(rows[i].Children, w.ChildID)
		statuses[w.FanoutKey] = append(statuses[w.FanoutKey], w.Status)
		if w.EndedAt.After(ends[w.FanoutKey]) {
			ends[w.FanoutKey] = w.EndedAt
		}
	}
	for _, row := range rows {
		row.Status = jobStatus(statuses[row.ID])
		if row.unfinished() {
			unfinished = append(unfinished, row)
			continue
		}
		row.At = ends[row.ID]
		ended = append(ended, row)
	}
	return unfinished, ended
}

const (
	kindJob    = "job"
	jobRunning = "running"
	jobWaiting = "waiting"
)

// unfinished is a job that still runs or waits.
func (r Row) unfinished() bool {
	return r.Kind == kindJob && (r.Status == jobRunning || r.Status == jobWaiting)
}

// jobStatus folds the statuses of a job's workers. A stopped job is never "done".
func jobStatus(workers []string) string {
	has := func(statuses ...string) bool {
		return slices.ContainsFunc(workers, func(s string) bool { return slices.Contains(statuses, s) })
	}
	switch {
	case has("awaiting_input"):
		return jobWaiting
	case has("queued", "running"):
		return jobRunning
	case has("canceled"):
		return "stopped"
	case !has("succeeded"):
		return "failed"
	default:
		return "done"
	}
}
