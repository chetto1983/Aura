//go:build db_integration

package cron

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/db"
)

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
	params := mailAlertParams(t, owner)
	params.Kind, params.Payload = KindMailFollow, []byte(`{"text":"Mail seguite"}`)
	first, err := create(params)
	if err != nil {
		t.Fatalf("first sweep: %v", err)
	}
	if _, err := create(params); !db.IsUniqueViolation(err) {
		t.Fatalf("a second sweep of one identity: %v", err)
	}
	if _, err := create(mailAlertParams(t, owner)); err != nil {
		t.Fatalf("the same identity's alerts: %v", err)
	}
	if err := store.PauseTask(ctx, first.ID); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if _, err := create(params); !db.IsUniqueViolation(err) {
		t.Fatalf("a paused sweep must still hold its slot: %v", err)
	}
}
