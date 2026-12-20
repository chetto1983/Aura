//go:build db_integration

// Integration test for DeleteSettledOneShots against the real schema and the aura_app role.
// The task goes; its runs stay, with their task's id and no task, until the tick prunes them 48
// hours after they ended (0184 and 0189, prd.md §15 2026-12-20), and their notifications stay with
// them. Run via:
//
//	go test -tags db_integration -race -run TestDeleteSettledOneShots ./internal/cron -count=1
package cron

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fireOneShot creates an `at` task, marks it fired the way the tick does (next_run_at NULL),
// and records one run in runStatus. It returns the task and run ids.
func fireOneShot(t *testing.T, ctx context.Context, s *Store, runStatus string) (string, string) {
	t.Helper()
	taskID := makeOneShot(t, ctx, s)
	if err := s.UpdateNextRunAt(ctx, taskID, time.Time{}); err != nil {
		t.Fatalf("UpdateNextRunAt: %v", err)
	}
	run, err := s.InsertRun(ctx, taskID, 1)
	if err != nil {
		t.Fatalf("InsertRun: %v", err)
	}
	if runStatus != "running" {
		if err := s.CompleteRun(ctx, CompleteRunParams{
			RunID: run.ID, Status: runStatus, Summary: "fired", CompletedHash: uuid.NewString(),
		}); err != nil {
			t.Fatalf("CompleteRun: %v", err)
		}
	}
	return taskID, run.ID
}

// makeOneShot creates an `at` task that has not fired yet.
func makeOneShot(t *testing.T, ctx context.Context, s *Store) string {
	t.Helper()
	spec, err := ParseSchedule("at", "", 0, time.Now().Add(time.Hour), "Europe/Rome")
	if err != nil {
		t.Fatalf("ParseSchedule: %v", err)
	}
	task, err := s.CreateTask(ctx, CreateTaskParams{
		Kind: KindReminder, Spec: spec, Payload: []byte(`{"text":"one-shot"}`),
		NextRunAt: spec.RunAt, NotifyRoute: "whatsapp",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	t.Cleanup(func() { cleanupTask(t, s.pool, task.ID) })
	return task.ID
}

func owesNotification(t *testing.T, ctx context.Context, s *Store, runID, status string, attempts int) string {
	t.Helper()
	n, err := s.InsertPendingNotification(ctx, InsertPendingNotificationParams{
		RunID: runID, NotifyRoute: "whatsapp", Body: "one-shot", Attempts: attempts,
		Status: status, IdentityID: "local",
	})
	if err != nil {
		t.Fatalf("InsertPendingNotification: %v", err)
	}
	return n.ID
}

func taskGone(t *testing.T, ctx context.Context, s *Store, id string) bool {
	t.Helper()
	_, err := s.GetTask(ctx, id)
	if err != nil && !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("GetTask %s: %v", id, err)
	}
	return errors.Is(err, ErrTaskNotFound)
}

func rowCount(t *testing.T, ctx context.Context, s *Store, query, id string) int {
	t.Helper()
	var n int
	if err := s.pool.QueryRow(ctx, query, id).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func TestDeleteSettledOneShots(t *testing.T) {
	pool := migratedPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s := New(pool)
	const bound = 3

	delivered, deliveredRun := fireOneShot(t, ctx, s, "completed")
	owesNotification(t, ctx, s, deliveredRun, "delivered", 1)
	exhausted, exhaustedRun := fireOneShot(t, ctx, s, "failed")
	exhaustedNote := owesNotification(t, ctx, s, exhaustedRun, "failed", bound)

	running, _ := fireOneShot(t, ctx, s, "running")
	pending, pendingRun := fireOneShot(t, ctx, s, "completed")
	owesNotification(t, ctx, s, pendingRun, "pending", 0)
	retrying, retryingRun := fireOneShot(t, ctx, s, "completed")
	owesNotification(t, ctx, s, retryingRun, "failed", bound-1)

	unfired := makeOneShot(t, ctx, s)
	recurring, _ := seedTaskWithRuns(t, ctx, s, time.Now().UTC(), 1)
	if err := s.UpdateNextRunAt(ctx, recurring, time.Time{}); err != nil {
		t.Fatalf("UpdateNextRunAt recurring: %v", err)
	}

	cancelledFired, cancelledFiredRun := fireOneShot(t, ctx, s, "completed")
	cancelledUnfired := makeOneShot(t, ctx, s)
	cancelledOwing, cancelledOwingRun := fireOneShot(t, ctx, s, "completed")
	owesNotification(t, ctx, s, cancelledOwingRun, "pending", 0)
	cancelledRecurring, _ := seedTaskWithRuns(t, ctx, s, time.Now().UTC(), 0)
	for _, id := range []string{cancelledFired, cancelledUnfired, cancelledOwing, cancelledRecurring} {
		if err := s.CancelTask(ctx, id); err != nil {
			t.Fatalf("CancelTask %s: %v", id, err)
		}
	}

	n, err := s.DeleteSettledOneShots(ctx, bound)
	if err != nil {
		t.Fatalf("DeleteSettledOneShots: %v", err)
	}
	settled := map[string]string{
		"delivered": delivered, "exhausted retries": exhausted,
		"cancelled after firing": cancelledFired, "cancelled before firing": cancelledUnfired,
	}
	// At least, not exactly: the database is shared, and another one-shot may be settled.
	if n < int64(len(settled)) {
		t.Fatalf("deleted %d tasks, want at least the %d settled ones", n, len(settled))
	}
	for name, id := range settled {
		if !taskGone(t, ctx, s, id) {
			t.Errorf("%s one-shot %s survived the delete", name, id)
		}
	}
	for name, pair := range map[string][2]string{
		"delivered": {delivered, deliveredRun}, "exhausted retries": {exhausted, exhaustedRun},
		"cancelled after firing": {cancelledFired, cancelledFiredRun},
	} {
		var taskID string
		if err := s.pool.QueryRow(ctx, `SELECT coalesce(task_id::text, '') FROM aura.agent_job_runs WHERE id = $1::uuid`, pair[1]).Scan(&taskID); err != nil {
			t.Errorf("%s one-shot's run did not outlive its task: %v", name, err)
		} else if taskID != pair[0] {
			t.Errorf("%s one-shot's run has task id %q, want its deleted task's %s (0189)", name, taskID, pair[0])
		}
	}
	if c := rowCount(t, ctx, s, `SELECT count(*) FROM aura.pending_notifications WHERE id = $1::uuid`, exhaustedNote); c != 1 {
		t.Error("the exhausted notification went before its run")
	}
	kept := map[string]string{
		"still running": running, "notification pending": pending, "retry still owed": retrying,
		"not fired yet": unfired, "recurring": recurring,
		"cancelled, notification pending": cancelledOwing, "cancelled recurring": cancelledRecurring,
	}
	for name, id := range kept {
		if taskGone(t, ctx, s, id) {
			t.Errorf("%s task %s was deleted", name, id)
		}
	}
}
