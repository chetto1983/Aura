//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"
)

// 0189 drops the run's foreign key to its task: a task deleted after it keeps its id on its runs,
// and the prune still takes a run orphaned under 0184 with a NULL id. The down restores the
// ON DELETE SET NULL key, nulling the ids of tasks already gone, and the NULL-reading prune.
func TestMigrate0189KeepsADeletedTasksIDOnItsRuns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, _ := fresh0093Database(t, ctx, "aura_migrate0189_run_task_id")
	migrateToVersion(t, ctx, migrateURL, admin, 188)

	seedRun := func(status string) (task, run string) {
		t.Helper()
		if err := admin.QueryRow(ctx, `INSERT INTO aura.scheduler_tasks
(id, kind, schedule_kind, run_at, tz, payload, status, notify_route, identity_id)
VALUES (gen_random_uuid(), 'reminder', 'at', now(), 'UTC', '{"text":"[aura-misura] 0189"}'::jsonb, 'active', 'stdout', 'local')
RETURNING id::text`).Scan(&task); err != nil {
			t.Fatalf("seed task: %v", err)
		}
		if err := admin.QueryRow(ctx, `INSERT INTO aura.agent_job_runs (id, task_id, status, identity_id, task_kind, started_at, completed_at)
VALUES (gen_random_uuid(), $1, $2, 'local', 'reminder', now() - interval '3 days', CASE WHEN $2 = 'running' THEN NULL ELSE now() - interval '3 days' END)
RETURNING id::text`, task, status).Scan(&run); err != nil {
			t.Fatalf("seed run: %v", err)
		}
		return task, run
	}
	deleteTask := func(id string) {
		t.Helper()
		if _, err := admin.Exec(ctx, `DELETE FROM aura.scheduler_tasks WHERE id = $1`, id); err != nil {
			t.Fatalf("delete task: %v", err)
		}
	}
	taskOf := func(run string) string {
		t.Helper()
		var id string
		if err := admin.QueryRow(ctx, `SELECT coalesce(task_id::text, '') FROM aura.agent_job_runs WHERE id = $1`, run).Scan(&id); err != nil {
			t.Fatalf("read run %s: %v", run, err)
		}
		return id
	}
	fkey := `SELECT count(*) FROM pg_constraint WHERE conname = 'agent_job_runs_task_id_fkey' AND confdeltype = 'n'`

	legacyTask, legacy := seedRun("completed")
	deleteTask(legacyTask)
	if got := taskOf(legacy); got != "" {
		t.Fatalf("under 0188 the deleted task's run kept task id %q, want NULL", got)
	}
	keptTask, kept := seedRun("completed")
	runningTask, running := seedRun("running")

	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatal(err)
	}
	if got := count(t, ctx, admin, `SELECT count(*) FROM pg_constraint WHERE conname = 'agent_job_runs_task_id_fkey'`); got != 0 {
		t.Fatalf("the run's foreign key to its task survived 0189")
	}
	deleteTask(keptTask)
	deleteTask(runningTask)
	if got := taskOf(kept); got != keptTask {
		t.Errorf("a run whose task was deleted after 0189 has task id %q, want %s", got, keptTask)
	}
	var pruned int
	if err := admin.QueryRow(ctx, `SELECT aura.prune_ended_runs(NULL, now())`).Scan(&pruned); err != nil {
		t.Fatalf("prune: %v", err)
	}
	if pruned != 2 {
		t.Errorf("pruned %d runs, want the two ended orphans, the 0184 one with a NULL id included", pruned)
	}
	if got := count(t, ctx, admin, `SELECT count(*) FROM aura.agent_job_runs WHERE id = $1`, running); got != 1 {
		t.Error("a run still running when its task went was pruned")
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := count(t, ctx, admin, fkey); got != 1 {
		t.Error("after down the run's ON DELETE SET NULL key to its task is missing")
	}
	if got := taskOf(running); got != "" {
		t.Errorf("after down the running run of a deleted task has task id %q, want NULL", got)
	}
}
