package cron

// pause.go holds the scheduler's pause policy (prd.md §15): who may stop a task, how a
// paused task comes back, and the auto-pause that stops a task after repeated failed runs
// instead of letting it fail and notify on every occurrence.

import (
	"github.com/google/uuid"

	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// Who paused a task, stored in scheduler_tasks.paused_reason (migration 0138).
const (
	PausedByOperator = "operator"
	PausedByFailures = "failures"
	// PausedByIdentityDeactivated is a task whose owner was deactivated (migration 0150). The
	// purge deletes it when the grace window ends.
	PausedByIdentityDeactivated = "identity_deactivated"
	// PausedByConsent is an agent_job held until its operator approves its consent again
	// (migration 0166). A resume never lifts it.
	PausedByConsent = "consent"
)

const defaultPauseAfterFailures = 3

// ErrResumePastOneShot is a paused one-shot whose fire time has passed: resuming cannot give
// it a next fire, so it has to be edited to a new time instead.
var ErrResumePastOneShot = errors.New("its one-shot time has passed; edit it to a new time instead of resuming it")

// ErrResumeNeedsReapproval is a task paused for its consent: only its operator's re-approval of
// the tools it may use brings it back, or a new chat trial that schedules it again.
var ErrResumeNeedsReapproval = errors.New("this task needs re-approval of the tools it may use, not a resume; " +
	"ask Aura in chat to do it once and schedule it again")

// IsPausableKind reports whether a task of this kind may be paused, by the operator or by
// the scheduler. It is the cancel rule: a task the operator may not stop may not be paused. A
// message is cancelled, never paused: a resumed one would send text reviewed for another time.
func IsPausableKind(k TaskKind) bool {
	return IsCancellableKind(k) && k != KindMessage
}

// pauseAfterFailures resolves AURA_SCHEDULER_PAUSE_AFTER_FAILURES. Like the approval reminder
// interval, a valid value <= 0 disables auto-pause (returns 0); empty or invalid is the default.
func pauseAfterFailures() int {
	v := os.Getenv("AURA_SCHEDULER_PAUSE_AFTER_FAILURES")
	if v == "" {
		return defaultPauseAfterFailures
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return defaultPauseAfterFailures
	}
	return max(n, 0)
}

// PauseTask stops an active task from firing until it is resumed. A task that is not active
// (awaiting approval, already paused, cancelled or absent) is ErrTaskNotFound.
func (s *Store) PauseTask(ctx context.Context, id string) error {
	u, err := db.ParseUUID("uuid", id)
	if err != nil {
		return fmt.Errorf("pause task: %w", err)
	}
	n, err := s.q.PauseTaskRow(ctx, u)
	if err != nil {
		return fmt.Errorf("pause task %q: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("pause task %q: %w", id, ErrTaskNotFound)
	}
	return nil
}

// PauseIdentityTasks stops what a deactivated identity scheduled from firing (personKinds
// that pause; its message tasks are cancelled instead, CancelIdentityMessageTasks). A second
// call finds nothing active, so it changes nothing. A run already in progress still finishes.
func (s *Store) PauseIdentityTasks(ctx context.Context, identityID string) error {
	err := s.q.PauseIdentityTaskRows(ctx, sqlc.PauseIdentityTaskRowsParams{IdentityID: identityID, Kinds: pausableIdentityKinds()})
	if err != nil {
		return fmt.Errorf("pause tasks of identity %q: %w", identityID, err)
	}
	return nil
}

// CancelIdentityMessageTasks cancels a deactivated identity's message tasks, awaiting their
// review or approved, and returns their ids. Their drafts are declined first, by the caller.
func (s *Store) CancelIdentityMessageTasks(ctx context.Context, identityID string) ([]string, error) {
	rows, err := s.q.CancelIdentityMessageTasks(ctx, identityID)
	if err != nil {
		return nil, fmt.Errorf("cancel message tasks of identity %q: %w", identityID, err)
	}
	ids := make([]string, len(rows))
	for i, id := range rows {
		ids[i] = uuid.UUID(id.Bytes).String()
	}
	return ids, nil
}

// ResumeTask reactivates a paused task and returns its next fire, computed from now so the
// windows it missed while paused are not replayed. A task that is not paused is
// ErrTaskNotFound; one paused for its consent is ErrResumeNeedsReapproval; a one-shot whose time
// has passed is ErrResumePastOneShot.
func (s *Store) ResumeTask(ctx context.Context, id string, now time.Time) (time.Time, error) {
	task, err := s.GetTask(ctx, id)
	if err != nil {
		return time.Time{}, fmt.Errorf("resume task: %w", err)
	}
	if err := resumable(task); err != nil {
		return time.Time{}, fmt.Errorf("resume task %q: %w", id, err)
	}
	next, err := ResumeFire(task, now)
	if err != nil {
		return time.Time{}, fmt.Errorf("resume task %q: %w", id, err)
	}
	u, err := db.ParseUUID("uuid", id)
	if err != nil {
		return time.Time{}, fmt.Errorf("resume task: %w", err)
	}
	n, err := s.q.ResumeTaskRow(ctx, sqlc.ResumeTaskRowParams{ID: u, NextRunAt: tsOrNull(next)})
	if err != nil {
		return time.Time{}, fmt.Errorf("resume task %q: %w", id, err)
	}
	if n == 0 {
		// The row changed between the read and the update: say what it is now.
		missed := ErrTaskNotFound
		if current, err := s.GetTask(ctx, id); err == nil && current.PausedReason == PausedByConsent {
			missed = ErrResumeNeedsReapproval
		}
		return time.Time{}, fmt.Errorf("resume task %q: %w", id, missed)
	}
	return next, nil
}

// resumable is why a task cannot be resumed, or nil.
func resumable(task Task) error {
	switch {
	case task.Status != "paused":
		return ErrTaskNotFound
	case task.PausedReason == PausedByConsent:
		return ErrResumeNeedsReapproval
	}
	return nil
}

// ResumeFire is the next fire of a resumed task: its own schedule evaluated from now.
func ResumeFire(task Task, now time.Time) (time.Time, error) {
	spec, err := ParseSchedule(string(task.ScheduleKind), task.CronExpr, task.EveryMinutes, task.RunAt, task.TZ)
	if err != nil {
		return time.Time{}, err
	}
	next, err := FirstFire(spec, now)
	if errors.Is(err, ErrPastRunAt) {
		return time.Time{}, ErrResumePastOneShot
	}
	return next, err
}

// RunOutcome is a finished run's effect on its task.
type RunOutcome struct {
	ConsecutiveFailures int
	// PausedNow is true when this run's failure is the one that paused the task: a task the
	// operator paused mid-run, or one already paused by an earlier failure, is not.
	PausedNow bool
}

// RecordRunOutcome resets the task's failure count on success, or increments it on failure
// and pauses the task when the count reaches pauseAfter (0 never pauses).
func (s *Store) RecordRunOutcome(ctx context.Context, taskID string, succeeded bool, pauseAfter int) (RunOutcome, error) {
	u, err := db.ParseUUID("uuid", taskID)
	if err != nil {
		return RunOutcome{}, fmt.Errorf("record run outcome: %w", err)
	}
	row, err := s.q.RecordTaskRunOutcome(ctx, sqlc.RecordTaskRunOutcomeParams{
		Succeeded:  succeeded,
		PauseAfter: int32(min(pauseAfter, 1<<30)), //nolint:gosec // G115: clamped above to fit int32.
		ID:         u,
	})
	if err != nil {
		return RunOutcome{}, fmt.Errorf("record run outcome %q: %w", taskID, err)
	}
	failures := int(row.ConsecutiveFailures)
	return RunOutcome{
		ConsecutiveFailures: failures,
		PausedNow:           row.PausedReason.String == PausedByFailures && failures == pauseAfter,
	}, nil
}
