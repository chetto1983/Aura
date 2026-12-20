//go:build db_integration

// Integration tests for the run history a fired one-shot leaves behind (prd.md §15, 2026-12-20):
// its runs outlive the task, the tick prunes them 48 hours after they ended, and an identity
// purge removes them at once. As aura_app, which has no DELETE on aura.agent_job_runs.
package cron

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// orphanRun gives owner a task with one run that ended `ended` ago (still running when status is
// "running"), then deletes the task. It returns the run id.
func orphanRun(t *testing.T, s *Store, ctx context.Context, owner, status string, ended time.Duration) string {
	t.Helper()
	task := ownedTask(t, s, ctx, owner, KindReminder, "active")
	run := endedRun(t, s, ctx, task, status, ended)
	if _, err := s.pool.Exec(ctx, `DELETE FROM aura.scheduler_tasks WHERE id = $1`, task); err != nil {
		t.Fatalf("delete task: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = s.pool.Exec(bg, `UPDATE aura.agent_job_runs SET status = 'completed' WHERE id = $1 AND status = 'running'`, run)
		_, _ = s.pool.Exec(bg, `SELECT aura.prune_ended_runs($1, 'infinity')`, owner)
	})
	return run
}

// endedRun opens a run of task and, unless it is "running", ends it `ended` ago.
func endedRun(t *testing.T, s *Store, ctx context.Context, task, status string, ended time.Duration) string {
	t.Helper()
	run, err := s.InsertRun(ctx, task, 1)
	if err != nil {
		t.Fatalf("InsertRun: %v", err)
	}
	if status != "running" {
		if err := s.CompleteRun(ctx, CompleteRunParams{RunID: run.ID, Status: status, Summary: "fired", CompletedHash: uuid.NewString()}); err != nil {
			t.Fatalf("CompleteRun: %v", err)
		}
	}
	at := time.Now().Add(-ended)
	if _, err := s.pool.Exec(ctx, `
		UPDATE aura.agent_job_runs
		SET started_at = $2::timestamptz, last_heartbeat_at = $2::timestamptz,
			completed_at = CASE WHEN status = 'running' THEN NULL ELSE $2::timestamptz END
		WHERE id = $1`, run.ID, at); err != nil {
		t.Fatalf("backdate run: %v", err)
	}
	return run.ID
}

// awaitBlockedBy waits until another session waits on a lock tx holds, so tx commits only after
// that session reached the lock; a sleep could let the commit land first and the test pass without
// the lock. It fails the test after 10 s.
func awaitBlockedBy(t *testing.T, ctx context.Context, s *Store, tx pgx.Tx) {
	t.Helper()
	var holder int
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&holder); err != nil {
		t.Fatalf("backend pid: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var blocked bool
		if err := s.pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1::int = ANY (pg_blocking_pids(pid)))`, holder,
		).Scan(&blocked); err != nil {
			t.Fatalf("read the blocked sessions: %v", err)
		}
		if blocked {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no session waited on the open transaction's lock within 10 s")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func runExists(t *testing.T, s *Store, ctx context.Context, id string) bool {
	t.Helper()
	return rowExists(t, s, ctx, "agent_job_runs", id)
}

func TestAFiredOneShotsRunOutlivesItsTask(t *testing.T) {
	s := New(migratedPool(t))
	ctx := pauseCtx(t)
	owner := newOwner()
	origin := uuid.Must(uuid.NewV7()).String()
	payload := `{"text":"bere l'acqua — è ora","title":"Pillola \"blu\"","n":[1,2.5,null],"nested":{"ok":true}}`

	spec, err := ParseSchedule("at", "", 0, time.Now().Add(time.Hour), "Europe/Rome")
	if err != nil {
		t.Fatalf("ParseSchedule: %v", err)
	}
	task, err := s.CreateTask(ctx, CreateTaskParams{
		Kind: KindReminder, Spec: spec, Payload: []byte(payload), NextRunAt: spec.RunAt,
		NotifyRoute: "stdout", OriginConversationID: origin,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	t.Cleanup(func() { cleanupTask(t, s.pool, task.ID) })
	if _, err := s.pool.Exec(ctx, `UPDATE aura.scheduler_tasks SET identity_id = $2 WHERE id = $1`, task.ID, owner); err != nil {
		t.Fatalf("own task: %v", err)
	}
	if err := s.UpdateNextRunAt(ctx, task.ID, time.Time{}); err != nil {
		t.Fatalf("UpdateNextRunAt: %v", err)
	}
	from := time.Now().Add(-time.Minute)
	run := endedRun(t, s, ctx, task.ID, "completed", 0)

	if _, err := s.DeleteSettledOneShots(ctx, 3); err != nil {
		t.Fatalf("DeleteSettledOneShots: %v", err)
	}
	if !taskGone(t, ctx, s, task.ID) {
		t.Fatal("the fired one-shot was not deleted")
	}

	got, err := s.ListRunsForIdentity(ctx, owner, from, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatalf("ListRunsForIdentity: %v", err)
	}
	if len(got) != 1 || got[0].ID != run {
		t.Fatalf("runs = %+v, want the fired one-shot's run %s", got, run)
	}
	r := got[0]
	if r.TaskID != task.ID || r.TaskKind != KindReminder || r.OriginConversationID != origin || r.Status != "completed" {
		t.Errorf("run = %+v, want its deleted task's id %s, kind reminder, origin %s, completed", r, task.ID, origin)
	}
	var want, have any
	if err := json.Unmarshal([]byte(payload), &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(r.TaskPayload, &have); err != nil {
		t.Fatalf("payload %q is not JSON: %v", r.TaskPayload, err)
	}
	if !reflect.DeepEqual(want, have) {
		t.Errorf("payload = %s, want %s", r.TaskPayload, payload)
	}
}

func TestPruneOrphanRunsKeepsTheLast48Hours(t *testing.T) {
	s := New(migratedPool(t))
	ctx := pauseCtx(t)
	owner := newOwner()

	old := orphanRun(t, s, ctx, owner, "completed", 49*time.Hour)
	oldNote := owesNotification(t, ctx, s, old, "delivered", 1)
	// A run orphaned under 0184 lost its task's id; the prune still knows it has no task.
	legacy := orphanRun(t, s, ctx, owner, "completed", 49*time.Hour)
	if _, err := s.pool.Exec(ctx, `UPDATE aura.agent_job_runs SET task_id = NULL WHERE id = $1`, legacy); err != nil {
		t.Fatalf("orphan the run the 0184 way: %v", err)
	}
	recent := orphanRun(t, s, ctx, owner, "failed", 47*time.Hour)
	running := orphanRun(t, s, ctx, owner, "running", 100*time.Hour)
	recovered := orphanRun(t, s, ctx, owner, "running", 100*time.Hour)
	if err := s.MarkUnknownRecovery(ctx, recovered); err != nil {
		t.Fatalf("MarkUnknownRecovery: %v", err)
	}
	live := ownedTask(t, s, ctx, owner, KindReminder, "active")
	ancient := endedRun(t, s, ctx, live, "completed", 1000*time.Hour)

	n, err := s.PruneOrphanRuns(ctx, time.Now())
	if err != nil {
		t.Fatalf("PruneOrphanRuns: %v", err)
	}
	if n < 3 {
		t.Errorf("pruned %d runs, want at least the two 49-hour and the recovered orphans", n)
	}
	for name, id := range map[string]string{"ended 49 h ago": old, "orphaned under 0184": legacy, "unknown_recovery 100 h ago": recovered} {
		if runExists(t, s, ctx, id) {
			t.Errorf("the orphan run %s survived the prune", name)
		}
	}
	if c := rowCount(t, ctx, s, `SELECT count(*) FROM aura.pending_notifications WHERE id = $1::uuid`, oldNote); c != 0 {
		t.Error("the pruned run's notification survived it")
	}
	for name, id := range map[string]string{"ended 47 h ago": recent, "still running": running, "of a live task": ancient} {
		if !runExists(t, s, ctx, id) {
			t.Errorf("the run %s was pruned", name)
		}
	}
}

func TestTwoTicksPruneAtOnce(t *testing.T) {
	s := New(migratedPool(t))
	ctx := pauseCtx(t)
	owner := newOwner()
	runs := make([]string, 0, 6)
	for range 6 {
		runs = append(runs, orphanRun(t, s, ctx, owner, "completed", 50*time.Hour))
	}

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { _, errs[i] = s.PruneOrphanRuns(ctx, time.Now()) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("prune %d: %v", i, err)
		}
	}
	for _, id := range runs {
		if runExists(t, s, ctx, id) {
			t.Errorf("run %s survived two prunes", id)
		}
	}
}

// A prune that meets a run whose finish is not committed yet reads it as running, its committed
// version: it keeps the run without waiting on the finish's row lock, and once the finish commits
// the run ended just now. The prune runs inside the finish's window, bounded, so a prune that
// waited would fail here instead of hanging.
func TestAPruneLeavesARunThatIsJustFinishing(t *testing.T) {
	s := New(migratedPool(t))
	ctx := pauseCtx(t)
	owner := newOwner()
	finishing := orphanRun(t, s, ctx, owner, "running", 100*time.Hour)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE aura.agent_job_runs SET status = 'completed', completed_at = now() WHERE id = $1`, finishing); err != nil {
		t.Fatalf("finish the run: %v", err)
	}
	pruneCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := s.PruneOrphanRuns(pruneCtx, time.Now()); err != nil {
		t.Fatalf("PruneOrphanRuns while the run finishes: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := s.PruneOrphanRuns(ctx, time.Now()); err != nil {
		t.Fatalf("PruneOrphanRuns after the finish: %v", err)
	}
	if !runExists(t, s, ctx, finishing) {
		t.Error("a run that finished while the prune ran was pruned: it ended just now")
	}
}

func TestARunIsNotOpenedForATaskBeingDeleted(t *testing.T) {
	s := New(migratedPool(t))
	ctx := pauseCtx(t)
	task := ownedTask(t, s, ctx, newOwner(), KindReminder, "active")

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM aura.scheduler_tasks WHERE id = $1`, task); err != nil {
		t.Fatalf("delete the task: %v", err)
	}
	done := make(chan error, 1)
	go func() { _, err := s.InsertRun(ctx, task, 1); done <- err }()
	awaitBlockedBy(t, ctx, s, tx)
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := <-done; err == nil {
		t.Error("a run was opened for a task whose delete committed while the insert read it")
	}
	var runs int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM aura.agent_job_runs WHERE task_id = $1`, task).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if runs != 0 {
		t.Errorf("the deleted task has %d runs, want 0", runs)
	}
}

func TestDeleteIdentityTasksLeavesThePurgedIdentityNoRuns(t *testing.T) {
	s := New(migratedPool(t))
	ctx := pauseCtx(t)
	a, b := newOwner(), newOwner()

	endedRun(t, s, ctx, ownedTask(t, s, ctx, a, KindAgentJob, "active"), "completed", time.Minute)
	endedRun(t, s, ctx, ownedTask(t, s, ctx, a, KindMemoryTidy, "active"), "failed", 0)
	orphanRun(t, s, ctx, a, "completed", time.Hour)
	// Ended a minute ahead of this clock: the database's clock may run ahead of the daemon's.
	orphanRun(t, s, ctx, a, "completed", -time.Minute)
	kept := orphanRun(t, s, ctx, b, "completed", time.Hour)

	if err := s.DeleteIdentityTasks(ctx, a); err != nil {
		t.Fatalf("DeleteIdentityTasks: %v", err)
	}
	if c := rowCount(t, ctx, s, `SELECT count(*) FROM aura.agent_job_runs WHERE identity_id = $1`, a); c != 0 {
		t.Errorf("the purged identity kept %d runs", c)
	}
	if !runExists(t, s, ctx, kept) {
		t.Error("another identity's orphan run went with the purge")
	}
}

func TestTheAppRoleCanPruneButNotDeleteRuns(t *testing.T) {
	s := New(migratedPool(t))
	ctx := pauseCtx(t)
	run := orphanRun(t, s, ctx, newOwner(), "completed", time.Hour)

	var pgErr *pgconn.PgError
	if _, err := s.pool.Exec(ctx, `DELETE FROM aura.agent_job_runs WHERE id = $1`, run); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("a plain DELETE as aura_app = %v, want insufficient_privilege", err)
	}
	if _, err := s.pool.Exec(ctx, `SELECT aura.prune_ended_runs(NULL, now() - interval '48 hours')`); err != nil {
		t.Fatalf("aura_app cannot execute the prune: %v", err)
	}
	var definer bool
	var owner string
	var config []string
	if err := s.pool.QueryRow(ctx, `
		SELECT p.prosecdef, pg_get_userbyid(p.proowner), coalesce(p.proconfig, '{}')
		FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = 'aura' AND p.proname = 'prune_ended_runs'`).Scan(&definer, &owner, &config); err != nil {
		t.Fatalf("read the function: %v", err)
	}
	if !definer || owner != "aura_migrate" || len(config) != 1 || config[0] != "search_path=pg_catalog, aura" {
		t.Errorf("prune_ended_runs: definer=%v owner=%s config=%v", definer, owner, config)
	}
	var publicCan bool
	if err := s.pool.QueryRow(ctx, `SELECT has_function_privilege('public', 'aura.prune_ended_runs(text, timestamptz)', 'EXECUTE')`).Scan(&publicCan); err != nil {
		t.Fatal(err)
	}
	if publicCan {
		t.Error("PUBLIC can execute the prune")
	}
}
