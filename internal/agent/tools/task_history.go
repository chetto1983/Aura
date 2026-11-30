package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/utf8cut"
)

// The history page: a few runs by default, never more than the model can read at once, and each
// summary bounded so one verbose job cannot crowd out the others.
const (
	defaultHistoryRuns = 5
	maxHistoryRuns     = 20
	historySummaryRune = 1500
)

// TaskRun is one past run of a scheduled task, as the history action shows it.
type TaskRun struct {
	StartedAt time.Time
	Status    string
	Summary   string
	LastError string
}

// actionHistory reads what a task's runs produced. Measured on the lab VM on 2026-11-28: after a
// run_now the model could see only that the task had gone back to its cadence, so it slept and
// polled for a report that was already on the run ledger. It mutates nothing, so it skips the
// mutation guard requireTaskID applies.
func (t *TaskTool) actionHistory(ctx context.Context, raw json.RawMessage) (ToolResult, error) {
	var a taskArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return ToolResult{}, fmt.Errorf("task history args: %w", err)
	}
	id := strings.TrimSpace(a.TaskID)
	if id == "" {
		return ToolResult{}, fmt.Errorf("task history: task_id is required")
	}
	runs, err := t.Store.ListTaskRuns(ctx, id, historyLimit(a.Limit))
	if err != nil {
		return ToolResult{}, fmt.Errorf("task history: %w", err)
	}
	queued, err := t.runQueued(ctx, id, runs)
	if err != nil {
		return ToolResult{}, fmt.Errorf("task history: %w", err)
	}
	s := renderTaskRuns(id, runs)
	if queued {
		s = queuedRunNotice + "\n" + s
	}
	return ToolResult{Preview: s, Bytes: len(s)}, nil
}

// queuedRunNotice keeps a history read right after run_now from reading as "nothing ran", or as
// an older run's outcome (measured 2026-11-29).
const queuedRunNotice = "A run of this task is queued and the scheduler has not started it yet, " +
	"so its outcome is not available. Do not poll or sleep."

// runQueued reports a run that is due and not started. The scheduler writes the run's row when it
// claims a task, before it moves next_run_at on, so a due active task with no running run is one
// it has not reached.
func (t *TaskTool) runQueued(ctx context.Context, id string, runs []TaskRun) (bool, error) {
	if slices.ContainsFunc(runs, func(r TaskRun) bool { return r.Status == "running" }) {
		return false, nil
	}
	tasks, err := t.Store.ListScheduledTasks(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(tasks, func(task ScheduledTask) bool {
		return strings.EqualFold(task.ID, id) && task.Status == "active" &&
			!task.NextRunAt.IsZero() && !task.NextRunAt.After(time.Now())
	}), nil
}

func historyLimit(asked int) int {
	switch {
	case asked <= 0:
		return defaultHistoryRuns
	case asked > maxHistoryRuns:
		return maxHistoryRuns
	default:
		return asked
	}
}

// renderTaskRuns keeps the store's newest-first order.
func renderTaskRuns(id string, runs []TaskRun) string {
	if len(runs) == 0 {
		return "no runs for task " + id
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d run(s) of task %s, newest first:\n", len(runs), id)
	for _, r := range runs {
		fmt.Fprintf(&b, "\n- %s %s\n", r.StartedAt.UTC().Format(time.RFC3339), r.Status)
		if r.Summary != "" {
			fmt.Fprintf(&b, "  summary: %s\n", utf8cut.EllipsizeRunes(r.Summary, historySummaryRune))
		}
		if r.LastError != "" {
			fmt.Fprintf(&b, "  error: %s\n", r.LastError)
		}
	}
	return b.String()
}
