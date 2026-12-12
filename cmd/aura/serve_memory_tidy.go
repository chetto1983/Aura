// serve_memory_tidy.go is the switch of a person's weekly memory tidy: their one memory_tidy task,
// created when they first turn it on, paused while it is off
// (docs/superpowers/specs/2026-12-12-memory-tidy-system-job-design.md).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/pimwatch"
)

// memoryTidyCron is Sunday at 03:00, in the person's zone.
const memoryTidyCron = "0 3 * * 0"

// memoryTidyTasks is the part of *cron.Store the switch uses.
type memoryTidyTasks interface {
	ListLiveTasksOfKind(ctx context.Context, identityID string, kind cron.TaskKind) ([]cron.Task, error)
	ListRunsForTask(ctx context.Context, taskID string, limit, offset int) ([]cron.Run, error)
	CreateTask(ctx context.Context, p cron.CreateTaskParams) (cron.Task, error)
	PauseTask(ctx context.Context, id string) error
	ResumeTask(ctx context.Context, id string, now time.Time) (time.Time, error)
}

type memoryTidy struct {
	tasks  memoryTidyTasks
	locale pimwatch.Locale
}

// newMemoryTidy returns nil where there is no memory to tidy.
func newMemoryTidy(chat *chatEnv) *memoryTidy {
	if chat.pool == nil || memoryTenantWalk(chat, "memory tidy", nil) == nil {
		return nil
	}
	return &memoryTidy{tasks: cron.New(chat.pool), locale: chat.pimWatch().locale}
}

// task is the person's one tidy, active or paused, if they ever turned it on. The database keeps it
// to one (migration 0172).
func (m *memoryTidy) task(ctx context.Context, identityID string) (cron.Task, bool, error) {
	tasks, err := m.tasks.ListLiveTasksOfKind(ctx, identityID, cron.KindMemoryTidy)
	if err != nil || len(tasks) == 0 {
		return cron.Task{}, false, err
	}
	return tasks[0], true, nil
}

func (m *memoryTidy) Status(ctx context.Context, identityID string) (agui.MemoryTidyStatus, error) {
	task, found, err := m.task(ctx, identityID)
	if err != nil || !found {
		return agui.MemoryTidyStatus{}, err
	}
	runs, err := m.tasks.ListRunsForTask(ctx, task.ID, 1, 0)
	if err != nil {
		return agui.MemoryTidyStatus{}, err
	}
	status := agui.MemoryTidyStatus{TZ: task.TZ}
	if len(runs) > 0 {
		status.LastRunFailed = runs[0].Status == "failed" || runs[0].Status == tidyKilled
	}
	if task.Status == "active" {
		status.Enabled, status.NextRunAt = true, &task.NextRunAt
	}
	return status, nil
}

// SetEnabled reads the state again after it: a second click that lost its race finds what the first
// one left, and that is what it wanted.
func (m *memoryTidy) SetEnabled(ctx context.Context, identityID string, on bool) (agui.MemoryTidyStatus, error) {
	task, found, err := m.task(ctx, identityID)
	if err != nil {
		return agui.MemoryTidyStatus{}, err
	}
	switch {
	case on && !found:
		err = m.create(ctx, identityID)
	case on && task.Status == "paused":
		_, err = m.tasks.ResumeTask(ctx, task.ID, time.Now().UTC())
	case !on && found && task.Status == "active":
		err = m.tasks.PauseTask(ctx, task.ID)
	}
	if err != nil && !db.IsUniqueViolation(err) && !errors.Is(err, cron.ErrTaskNotFound) {
		return agui.MemoryTidyStatus{}, err
	}
	return m.Status(ctx, identityID)
}

// create schedules the tidy with no origin, so its first report opens a conversation titled with
// the payload's text, and on stdout, so nothing is pushed to the person.
func (m *memoryTidy) create(ctx context.Context, identityID string) error {
	schedule, err := cron.ParseSchedule(string(cron.KindCron), memoryTidyCron, 0, time.Time{}, m.locale.Location(ctx, identityID).String())
	if err != nil {
		return err
	}
	next, err := cron.NextRunAt(schedule, time.Now().UTC())
	if err != nil {
		return err
	}
	title := "Memory tidy"
	if m.locale.Language(ctx, identityID) == pimwatch.LangIT {
		title = "Riordino della memoria"
	}
	payload, err := json.Marshal(map[string]string{"text": title})
	if err != nil {
		return err
	}
	_, err = m.tasks.CreateTask(ctx, cron.CreateTaskParams{
		Kind: cron.KindMemoryTidy, Spec: schedule, Payload: payload, NextRunAt: next,
		NotifyRoute: "stdout", IdentityID: identityID,
	})
	return err
}

// tidyKilled is the ledger's status for a run whose process died: the orphan scan sets it.
const tidyKilled = "unknown_recovery"

// tidyHistoryRuns is how far back the last report is looked for: half a year of quiet Sundays.
const tidyHistoryRuns = 25

// tidyHistory reads a tidy's earlier runs from the scheduler's ledger.
type tidyHistory struct {
	runs interface {
		ListRunsForTask(ctx context.Context, taskID string, limit, offset int) ([]cron.Run, error)
	}
}

var _ handlers.TidyHistory = tidyHistory{}

// LastTidy counts completed runs alone. A failed one may have stopped before it read everything, so
// the next run looks at the same changes again. A killed one told nobody what it did, so the next
// run says so.
func (h tidyHistory) LastTidy(ctx context.Context, taskID string) (handlers.TidyRun, error) {
	runs, err := h.runs.ListRunsForTask(ctx, taskID, tidyHistoryRuns, 0)
	if err != nil {
		return handlers.TidyRun{}, err
	}
	var last handlers.TidyRun
	for _, run := range runs {
		if run.Status == tidyKilled && last.CompletedAt.IsZero() {
			last.Interrupted = true
		}
		if run.Status != "completed" {
			continue
		}
		if last.CompletedAt.IsZero() {
			last.CompletedAt = run.CompletedAt
		}
		if !handlers.IsQuietTidy(run.Summary) {
			last.Report = run.Summary
			break
		}
	}
	return last, nil
}
