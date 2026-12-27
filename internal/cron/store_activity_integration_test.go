//go:build db_integration

package cron

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// runAt opens a run of taskID and backdates its start, the fixture a window read needs.
func runAt(t *testing.T, s *Store, ctx context.Context, taskID string, at time.Time) {
	t.Helper()
	run, err := s.InsertRun(ctx, taskID, 5)
	if err != nil {
		t.Fatalf("InsertRun: %v", err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE aura.agent_job_runs SET started_at = $2 WHERE id = $1`, run.ID, at); err != nil {
		t.Fatalf("backdate run: %v", err)
	}
}

func TestListRunsForIdentityScopesAndFilters(t *testing.T) {
	s := New(migratedPool(t))
	ctx := pauseCtx(t)
	a, b := newOwner(), newOwner()
	origin := uuid.Must(uuid.NewV7()).String()
	from := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	to := from.Add(time.Hour)
	inside := from.Add(10 * time.Minute)

	job := ownedTask(t, s, ctx, a, KindAgentJob, "active")
	if _, err := s.pool.Exec(ctx, `UPDATE aura.scheduler_tasks SET origin_conversation_id = $2 WHERE id = $1`, job, origin); err != nil {
		t.Fatal(err)
	}
	runAt(t, s, ctx, job, inside)
	runAt(t, s, ctx, job, from.Add(20*time.Minute))
	runAt(t, s, ctx, job, from.Add(-time.Minute))
	runAt(t, s, ctx, job, to)
	runAt(t, s, ctx, ownedTask(t, s, ctx, a, KindMailAlert, "active"), inside)
	runAt(t, s, ctx, ownedTask(t, s, ctx, a, KindMailFollow, "active"), inside)
	runAt(t, s, ctx, ownedTask(t, s, ctx, a, KindProposals, "active"), inside)
	runAt(t, s, ctx, ownedTask(t, s, ctx, a, KindRetentionSweep, "active"), inside)
	runAt(t, s, ctx, ownedTask(t, s, ctx, b, KindAgentJob, "active"), inside)

	got, err := s.ListRunsForIdentity(ctx, a, from, to)
	if err != nil {
		t.Fatalf("ListRunsForIdentity: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d runs, want the 2 agent_job runs inside the window: %+v", len(got), got)
	}
	for _, r := range got {
		if r.TaskID != job || r.TaskKind != KindAgentJob || r.OriginConversationID != origin || string(r.TaskPayload) != `{"text": "orig"}` {
			t.Errorf("run = %+v, want task %s, kind agent_job, origin %s, its payload", r, job, origin)
		}
	}
	if !got[0].StartedAt.Before(got[1].StartedAt) {
		t.Errorf("runs are not oldest first: %v, %v", got[0].StartedAt, got[1].StartedAt)
	}
}

func TestListUpcomingForIdentity(t *testing.T) {
	s := New(migratedPool(t))
	ctx := pauseCtx(t)
	a, b := newOwner(), newOwner()
	active := ownedTask(t, s, ctx, a, KindReminder, "active")
	pending := ownedTask(t, s, ctx, a, KindAgentJob, "pending_approval")
	if err := s.PauseTask(ctx, ownedTask(t, s, ctx, a, KindReminder, "active")); err != nil {
		t.Fatalf("PauseTask: %v", err)
	}
	ownedTask(t, s, ctx, a, KindRetentionSweep, "active")
	ownedTask(t, s, ctx, a, KindMailFollow, "active")
	ownedTask(t, s, ctx, a, KindProposals, "active")
	ownedTask(t, s, ctx, b, KindReminder, "active")
	// A fired one-shot waits for its deletion with no next fire: it will not fire again. A card
	// awaiting its approval is listed whatever its fire time.
	fired := ownedTask(t, s, ctx, a, KindReminder, "active")
	unfired := ownedTask(t, s, ctx, a, KindMessage, "pending_approval")
	for _, id := range []string{fired, unfired} {
		if err := s.UpdateNextRunAt(ctx, id, time.Time{}); err != nil {
			t.Fatalf("UpdateNextRunAt: %v", err)
		}
	}

	got, err := s.ListUpcomingForIdentity(ctx, a, 5)
	if err != nil {
		t.Fatalf("ListUpcomingForIdentity: %v", err)
	}
	seen := map[string]bool{}
	for _, task := range got {
		seen[task.ID] = true
	}
	if len(got) != 3 || !seen[active] || !seen[pending] || !seen[unfired] {
		t.Fatalf("got %v, want A's active %s, pending %s and pending with no fire %s", seen, active, pending, unfired)
	}
	if one, err := s.ListUpcomingForIdentity(ctx, a, 1); err != nil || len(one) != 1 {
		t.Errorf("limit 1 = %d rows, %v", len(one), err)
	}
}
