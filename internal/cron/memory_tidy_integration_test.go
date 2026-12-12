//go:build db_integration

package cron

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/db"
)

func tidyParams(t *testing.T, identityID string) CreateTaskParams {
	t.Helper()
	spec, err := ParseSchedule("cron", "0 3 * * 0", 0, time.Time{}, "Europe/Rome")
	if err != nil {
		t.Fatalf("ParseSchedule: %v", err)
	}
	return CreateTaskParams{
		Kind: KindMemoryTidy, Spec: spec, Payload: []byte(`{"text":"Memory tidy"}`),
		NextRunAt: time.Now().Add(time.Hour), NotifyRoute: string(RouteStdout), IdentityID: identityID,
	}
}

// Two clicks, or two tabs, must not leave a person with two tidies of one memory.
func TestTheDatabaseKeepsOneLiveMemoryTidyPerIdentity(t *testing.T) {
	pool := migratedPool(t)
	store := New(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	create := func(identityID string) (Task, error) {
		task, err := store.CreateTask(ctx, tidyParams(t, identityID))
		if err == nil {
			t.Cleanup(func() { cleanupTask(t, pool, task.ID) })
		}
		return task, err
	}

	owner := uuid.NewString()
	first, err := create(owner)
	if err != nil {
		t.Fatalf("first tidy: %v", err)
	}
	if _, err := create(owner); !db.IsUniqueViolation(err) {
		t.Fatalf("a second tidy of one identity: %v", err)
	}
	if _, err := create(uuid.NewString()); err != nil {
		t.Fatalf("another identity's tidy: %v", err)
	}
	if err := store.PauseTask(ctx, first.ID); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if _, err := create(owner); !db.IsUniqueViolation(err) {
		t.Fatalf("a tidy switched off must still hold its slot: %v", err)
	}
	if err := store.CancelTask(ctx, first.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := create(owner); err != nil {
		t.Fatalf("a cancelled tidy must free its slot: %v", err)
	}
}

// The down removes the tidies and their runs, so the narrowed kind list can come back over them.
func TestTheMemoryTidyKindMigratesBothWays(t *testing.T) {
	migrateURL := disposableMigrateURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	positionDisposableMigration(t, ctx, migrateURL, 172)
	pool, err := db.Open(ctx, &db.Config{URL: migrateURL})
	if err != nil {
		t.Fatalf("open disposable database: %v", err)
	}
	defer pool.Close()
	store := New(pool)
	task, err := store.CreateTask(ctx, tidyParams(t, uuid.NewString()))
	if err != nil {
		t.Fatalf("create under 0172: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO aura.agent_job_runs (id, task_id, status) VALUES ($1, $2, 'completed')`,
		uuid.NewString(), task.ID); err != nil {
		t.Fatalf("a run of it: %v", err)
	}

	if err := db.MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("revert 0172 over a live tidy: %v", err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM aura.scheduler_tasks WHERE kind = 'memory_tidy'`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("the down left %d tidies", left)
	}
	if _, err := store.CreateTask(ctx, tidyParams(t, uuid.NewString())); err == nil {
		t.Fatal("the reverted schema still admits a memory_tidy")
	}
	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("re-apply 0172: %v", err)
	}
	if _, err := store.CreateTask(ctx, tidyParams(t, uuid.NewString())); err != nil {
		t.Fatalf("create after re-applying 0172: %v", err)
	}
}
