package activity

import (
	"slices"

	"github.com/chetto1983/aura/internal/documents"
)

// jobRows makes one row of each background job: a job is one swarm_spawn call, whatever its
// number of workers. unfinished holds the rows that still run or wait.
func jobRows(workers []documents.ActivityJob) (unfinished, ended []Row) {
	var rows []Row
	statuses := map[string][]string{}
	index := map[string]int{}
	for _, w := range workers {
		i, seen := index[w.FanoutKey]
		if !seen {
			i = len(rows)
			index[w.FanoutKey] = i
			rows = append(rows, Row{
				At: w.CreatedAt, Kind: "job", ID: w.FanoutKey, Title: w.Title, ConversationID: w.ConversationID,
			})
		}
		rows[i].Children = append(rows[i].Children, w.ChildID)
		statuses[w.FanoutKey] = append(statuses[w.FanoutKey], w.Status)
	}
	for _, row := range rows {
		row.Status = jobStatus(statuses[row.ID])
		if row.Status == jobRunning || row.Status == jobWaiting {
			unfinished = append(unfinished, row)
		} else {
			ended = append(ended, row)
		}
	}
	return unfinished, ended
}

const (
	jobRunning = "running"
	jobWaiting = "waiting"
)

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
