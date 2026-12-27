//go:build db_integration

package cron

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/db"
)

func followSweepParams(t *testing.T, identityID string) CreateTaskParams {
	t.Helper()
	spec, err := ParseSchedule(string(KindEvery), "", MinScheduleEveryMinutes, time.Time{}, "Europe/Rome")
	if err != nil {
		t.Fatalf("ParseSchedule: %v", err)
	}
	return CreateTaskParams{
		Kind: KindMailFollow, Spec: spec, Payload: []byte(`{"text":"Mail seguite"}`),
		NextRunAt: time.Now().Add(time.Hour), NotifyRoute: string(RouteStdout), IdentityID: identityID,
	}
}

// Two follows at once must not leave a person with two sweeps telling the same reply.
func TestOneMailFollowTaskPerIdentity(t *testing.T) {
	pool := migratedPool(t)
	store := New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	create := func(params CreateTaskParams) (Task, error) {
		task, err := store.CreateTask(ctx, params)
		if err == nil {
			t.Cleanup(func() { cleanupTask(t, pool, task.ID) })
		}
		return task, err
	}

	owner := uuid.NewString()
	params := followSweepParams(t, owner)
	first, err := create(params)
	if err != nil {
		t.Fatalf("first sweep: %v", err)
	}
	if _, err := create(params); !db.IsUniqueViolation(err) {
		t.Fatalf("a second sweep of one identity: %v", err)
	}
	if _, err := create(tidyParams(t, owner)); err != nil {
		t.Fatalf("the same identity's tidy: %v", err)
	}
	if err := store.PauseTask(ctx, first.ID); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if _, err := create(params); !db.IsUniqueViolation(err) {
		t.Fatalf("a paused sweep must still hold its slot: %v", err)
	}
}

// The sweep's delivery moves when the person links or unlinks Telegram. A cockpit delivery names no
// conversation, so the next run moves the task to the main chat.
func TestAMailSweepMovesItsDelivery(t *testing.T) {
	pool := migratedPool(t)
	store := New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	task, err := store.CreateTask(ctx, followSweepParams(t, uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupTask(t, pool, task.ID) })

	thread := uuid.NewString()
	if err := store.SetTaskDelivery(ctx, task.ID, string(RouteTelegram), thread, []int64{42}); err != nil {
		t.Fatalf("move to telegram: %v", err)
	}
	got, err := store.GetTask(ctx, task.ID)
	if err != nil || got.NotifyRoute != "telegram" || got.OriginConversationID != thread || !slices.Equal(got.TelegramRecipients, []int64{42}) || got.Status != "active" {
		t.Fatalf("task = %+v, %v", got, err)
	}
	if err := store.PauseTask(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTaskDelivery(ctx, task.ID, string(RouteStdout), "", nil); err != nil {
		t.Fatalf("move back to the cockpit: %v", err)
	}
	got, err = store.GetTask(ctx, task.ID)
	if err != nil || got.NotifyRoute != "stdout" || got.OriginConversationID != "" || got.TelegramRecipients != nil || got.Status != "paused" {
		t.Fatalf("task = %+v, %v", got, err)
	}
	if err := store.CancelTask(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTaskDelivery(ctx, task.ID, string(RouteStdout), "", nil); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("a cancelled task's delivery moved: %v", err)
	}
}
