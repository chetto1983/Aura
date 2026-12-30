//go:build db_integration

// Integration tests for the GOV-03 scheduler-management store methods (store_manage.go):
// ListManageableTasks, RunTaskNow, UpdateTask. Shares the store_test.go
// harness (migratedPool / cleanupTask / testenv.Require). Run via:
//
//	go test -tags db_integration -race ./internal/cron -count=1
package cron

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// makeTask inserts a task at the given status and registers cleanup, returning its id.
func makeTask(t *testing.T, s *Store, ctx context.Context, kind TaskKind, status string) string {
	t.Helper()
	spec, err := ParseSchedule("cron", "30 9 * * *", 0, time.Time{}, "Europe/Rome")
	if err != nil {
		t.Fatalf("ParseSchedule: %v", err)
	}
	next, err := NextRunAt(spec, time.Now())
	if err != nil {
		t.Fatalf("NextRunAt: %v", err)
	}
	created, err := s.CreateTask(ctx, CreateTaskParams{
		Kind: kind, Spec: spec, Payload: []byte(`{"text":"orig"}`),
		NextRunAt: next, NotifyRoute: "stdout", Status: status,
	})
	if err != nil {
		t.Fatalf("CreateTask(%s): %v", status, err)
	}
	t.Cleanup(func() { cleanupTask(t, s.pool, created.ID) })
	return created.ID
}

func TestListManageableTasks_IncludesPendingApproval(t *testing.T) {
	pool := migratedPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := New(pool)

	active := makeTask(t, s, ctx, KindReminder, "active")
	pending := makeTask(t, s, ctx, KindAgentJob, "pending_approval")

	rows, err := s.ListManageableTasks(ctx)
	if err != nil {
		t.Fatalf("ListManageableTasks: %v", err)
	}
	seen := map[string]string{}
	for _, r := range rows {
		seen[r.ID] = r.Status
	}
	if seen[active] != "active" {
		t.Errorf("active task not listed as active: %v", seen[active])
	}
	if seen[pending] != "pending_approval" {
		t.Errorf("pending_approval task must appear on the board, got %q", seen[pending])
	}
}

// The conversation a task answers in is durable, so a task moved to the main chat (task_home.go) stays
// moved. The call that made it stays behind: a provider gives the same id to calls of two chats, and
// one of the main chat must make a task of its own there.
func TestAMovedTaskLeavesItsCallBehind(t *testing.T) {
	pool := migratedPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := New(pool)
	owner, main := uuid.NewString(), uuid.NewString()
	create := func(origin string) Task {
		t.Helper()
		spec, _ := ParseSchedule("every", "", 60, time.Time{}, "Europe/Rome")
		task, err := s.CreateTask(ctx, CreateTaskParams{
			Kind: KindReminder, Spec: spec, Payload: []byte(`{"text":"x"}`), NextRunAt: time.Now().Add(time.Hour), NotifyRoute: string(RouteStdout),
			IdentityID: owner, OriginConversationID: origin, OriginToolCallID: "functions.task:0",
		})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	t.Cleanup(func() { _ = s.DeleteIdentityTasks(context.Background(), owner) })
	ids := map[string]bool{}
	for range 2 {
		moved := create(uuid.NewString())
		if err := s.SetTaskOrigin(ctx, moved.ID, main); err != nil {
			t.Fatal(err)
		}
		got, err := s.GetTask(ctx, moved.ID)
		if err != nil || got.OriginConversationID != main {
			t.Fatalf("origin after the move = %q, %v, want %q", got.OriginConversationID, err, main)
		}
		ids[moved.ID] = true
	}
	ids[create(main).ID] = true
	if len(ids) != 3 {
		t.Errorf("%d tasks, want the two that moved and the main chat's own", len(ids))
	}
	if err := s.SetTaskOrigin(ctx, uuid.NewString(), main); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("moving an absent task err = %v, want ErrTaskNotFound", err)
	}
}

func TestRunTaskNow_AdvancesActiveOnly(t *testing.T) {
	pool := migratedPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := New(pool)

	active := makeTask(t, s, ctx, KindReminder, "active")
	before, err := s.GetTask(ctx, active)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if err := s.RunTaskNow(ctx, active); err != nil {
		t.Fatalf("RunTaskNow: %v", err)
	}
	after, err := s.GetTask(ctx, active)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if !after.NextRunAt.Before(before.NextRunAt) {
		t.Errorf("run-now must pull next_run_at earlier: before=%v after=%v", before.NextRunAt, after.NextRunAt)
	}
	// A pending task is not active → run-now misses (ErrTaskNotFound).
	pending := makeTask(t, s, ctx, KindAgentJob, "pending_approval")
	if err := s.RunTaskNow(ctx, pending); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("run-now on pending err = %v, want ErrTaskNotFound", err)
	}
}

func TestUpdateTask_RescheduleAndPayload(t *testing.T) {
	pool := migratedPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := New(pool)

	id := makeTask(t, s, ctx, KindReminder, "active")
	spec, err := ParseSchedule("every", "", 30, time.Time{}, "Europe/Rome")
	if err != nil {
		t.Fatalf("ParseSchedule: %v", err)
	}
	next, err := FirstFire(spec, time.Now())
	if err != nil {
		t.Fatalf("FirstFire: %v", err)
	}
	if err := s.UpdateTask(ctx, id, UpdateTaskParams{
		Spec: spec, NextRunAt: next, Payload: []byte(`{"text":"edited"}`), NotifyRoute: "whatsapp",
	}); err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	got, err := s.GetTask(ctx, id)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if got.ScheduleKind != KindEvery || got.EveryMinutes != 30 {
		t.Errorf("reschedule not applied: kind=%q every=%d", got.ScheduleKind, got.EveryMinutes)
	}
	if got.CronExpr != "" {
		t.Errorf("cron expr must clear on switch to every, got %q", got.CronExpr)
	}
	// payload is a jsonb column: Postgres reserializes it to canonical form (a space after
	// the colon), so a byte-for-byte compare against the literal we wrote spuriously fails.
	// Compare the JSON semantically by re-marshalling to compact form instead.
	var gotPayload map[string]any
	if err := json.Unmarshal(got.Payload, &gotPayload); err != nil {
		t.Fatalf("payload is not valid JSON: %v (raw %s)", err, got.Payload)
	}
	compactPayload, _ := json.Marshal(gotPayload)
	if got.NotifyRoute != "whatsapp" || string(compactPayload) != `{"text":"edited"}` {
		t.Errorf("payload/notify not updated: notify=%q payload=%s", got.NotifyRoute, got.Payload)
	}
}
