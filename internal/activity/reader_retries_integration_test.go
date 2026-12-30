//go:build db_integration

package activity

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// failedOneShot is a fired one-shot agent_job of owner whose runs all failed, each started at one
// of starts and ended a minute later, as its transient retries leave it. It returns the task id.
func failedOneShot(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner string, starts ...time.Time) string {
	t.Helper()
	s := cron.New(pool)
	spec, err := cron.ParseSchedule("at", "", 0, time.Now().Add(time.Hour), "Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, cron.CreateTaskParams{
		Kind: cron.KindAgentJob, Spec: spec, Payload: []byte(`{"goal":"[aura-misura] riassunto"}`),
		NextRunAt: spec.RunAt, NotifyRoute: "stdout", Status: "active", IdentityID: owner,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	for i, at := range starts {
		if _, err := pool.Exec(ctx, `INSERT INTO aura.agent_job_runs (id, task_id, status, last_error,
			completed_with_hash, identity_id, task_kind, task_payload, started_at, last_heartbeat_at, completed_at)
			SELECT $1::uuid, t.id, 'failed', $2, $1::uuid::text, t.identity_id, t.kind, t.payload, $3, $3, $4
			FROM aura.scheduler_tasks AS t WHERE t.id = $5`,
			uuid.NewString(), fmt.Sprintf("timeout %d", i+1), at, at.Add(time.Minute), task.ID); err != nil {
			t.Fatalf("seed run: %v", err)
		}
	}
	if err := s.UpdateNextRunAt(ctx, task.ID, time.Time{}); err != nil {
		t.Fatalf("UpdateNextRunAt: %v", err)
	}
	return task.ID
}

// A one-shot retried four times and then deleted is one "5 tentativi" row: its runs keep the task's
// id (0189). Another deleted one-shot failing in between stays its own row. The runs stay until 48
// hours after they ended, and go after. The day is long past, so no other test's run is that old.
func TestSnapshotCollapsesADeletedOneShotsRetries(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "activity-one-shot-retries")
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2025, 6, 10, 12, 0, 0, 0, loc)
	at := func(minute int) time.Time { return time.Date(2025, 6, 10, 9, minute, 0, 0, loc) }
	retried := failedOneShot(t, ctx, pool, owner, at(0), at(5), at(10), at(15), at(20))
	other := failedOneShot(t, ctx, pool, owner, at(7))
	store := cron.New(pool)
	if _, err := store.DeleteSettledOneShots(ctx, 3); err != nil {
		t.Fatalf("DeleteSettledOneShots: %v", err)
	}
	for _, id := range []string{retried, other} {
		if _, err := store.GetTask(ctx, id); err == nil {
			t.Fatalf("the fired one-shot %s was not deleted", id)
		}
	}

	snap, err := Reader{
		Scheduler: store, Approvals: toolapprovals.NewStore(pool),
		Jobs: documents.NewPostgresIngestionJobStore(pool),
		Zone: func(context.Context, string) *time.Location { return loc }, Now: func() time.Time { return now },
	}.Snapshot(ctx, owner)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	rows := snap.Days[0].Rows
	if len(rows) != 2 {
		t.Fatalf("today = %+v, want the retried one-shot's row and the other's", rows)
	}
	// Newest first: the other one-shot's 09:07 run, then the retried one's row at its first failure.
	if got := rows[1]; got.Attempts != 5 || got.LastError != "timeout 5" || !got.At.Equal(at(0)) {
		t.Errorf("retried one-shot = %+v, want 5 attempts from 09:00 ending on timeout 5", got)
	}
	if got := rows[0]; got.Attempts != 1 || got.LastError != "timeout 1" || !got.At.Equal(at(7)) {
		t.Errorf("other one-shot = %+v, want its own row of 1 attempt at 09:07", got)
	}

	lastEnd := at(21)
	for _, step := range []struct {
		after time.Duration
		left  int
	}{
		{47 * time.Hour, 6},
		{48 * time.Hour, 1},
		{48*time.Hour + time.Second, 0},
	} {
		if _, err := store.PruneOrphanRuns(ctx, lastEnd.Add(step.after)); err != nil {
			t.Fatalf("PruneOrphanRuns: %v", err)
		}
		var left int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM aura.agent_job_runs WHERE identity_id = $1`, owner).Scan(&left); err != nil {
			t.Fatal(err)
		}
		if left != step.left {
			t.Errorf("%v after the last run ended: %d runs left, want %d", step.after, left, step.left)
		}
	}
}
