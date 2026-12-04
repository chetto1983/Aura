//go:build db_integration

package runner

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/cron"
)

// creationPause seeds the scheduled_task_approval pause an agent_job carried before the consent
// card replaced it, the way the old approval sweep minted it.
func creationPause(t *testing.T, x expireRig, taskID string) string {
	t.Helper()
	rc, err := json.Marshal(map[string]string{"type": "scheduled_task_approval", "task_id": taskID})
	if err != nil {
		t.Fatal(err)
	}
	token, err := seedApprovalPause(ownerCtx(), x.r, x.conv, "Scheduled agent_job task "+taskID[:8]+
		" needs your approval. Approve or reject it below.", rc, allResumeDecisions())
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// requireNothingCreated checks the task kept its status, no consent was written for it, and the
// pause was closed with a decline carrying the upgrade answer, the only tool turn the model reads.
func requireNothingCreated(t *testing.T, x expireRig, taskID, status, token string) {
	t.Helper()
	var got string
	var consents, events int
	if err := x.pool.QueryRow(ownerCtx(), `SELECT status FROM aura.scheduler_tasks WHERE id = $1`, taskID).Scan(&got); err != nil {
		t.Fatal(err)
	}
	var action, answer string
	var turns []string
	asOwner(t, x.pool, localIdentityID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ownerCtx(), `SELECT (SELECT count(*) FROM aura.scheduler_task_consents WHERE task_id = $1),
			(SELECT count(*) FROM aura.scheduler_task_consent_events WHERE task_id = $1)`, taskID).Scan(&consents, &events); err != nil {
			return err
		}
		if err := tx.QueryRow(ownerCtx(), `SELECT resumed_answer->>'action', resumed_answer->>'content'
			FROM aura.paused_states WHERE token = $1 AND resumed_at IS NOT NULL`, token).Scan(&action, &answer); err != nil {
			return err
		}
		rows, err := tx.Query(ownerCtx(), `SELECT content FROM aura.conversation_turns
			WHERE conversation_id = $1 AND role = 'tool'`, x.conv)
		if err != nil {
			return err
		}
		turns, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if got != status || consents != 0 || events != 0 {
		t.Errorf("task %s, %d consents, %d consent events; want %s and none", got, consents, events, status)
	}
	if action != askuser.ActionDecline || answer != StaleCreationPauseAnswer {
		t.Errorf("pause closed with %s %q; want a decline carrying the upgrade answer", action, answer)
	}
	if len(turns) != 1 || turns[0] != StaleCreationPauseAnswer {
		t.Errorf("tool turns %q; want only the upgrade answer", turns)
	}
	if len(x.pending(t)) != 0 {
		t.Error("the creation pause is still open")
	}
}

// Review Focus 4: a creation card from before the upgrade, answered after it, creates nothing and
// tells the model why, whatever the operator pressed or typed.
func TestAStaleCreationCardCreatesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		status string
		submit func(x expireRig, token string) error
	}{
		"an accept": {"cancelled", func(x expireRig, token string) error {
			_, err := x.r.SubmitAnswer(ownerCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: "yes"})
			return err
		}},
		"a decline": {"cancelled", func(x expireRig, token string) error {
			_, err := x.r.SubmitAnswer(ownerCtx(), token, ResponseInput{Action: askuser.ActionDecline})
			return err
		}},
		"a typed reply": {"cancelled", func(x expireRig, token string) error {
			_, err := x.r.SubmitAnswer(ownerCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: "sì, ma alle 9"})
			return err
		}},
		"a batch accept": {"cancelled", func(x expireRig, token string) error {
			_, err := x.r.SubmitAnswers(ownerCtx(), map[string]ResponseInput{token: {Action: askuser.ActionAccept, Content: "yes"}})
			return err
		}},
		"an accept of a task still pending": {"pending_approval", func(x expireRig, token string) error {
			_, err := x.r.SubmitAnswer(ownerCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: "yes"})
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			x := newExpireRig(t)
			id := x.task(t, cron.KindAgentJob, time.Now().Add(time.Hour))
			if _, err := x.pool.Exec(context.Background(), `UPDATE aura.scheduler_tasks SET status = $2 WHERE id = $1`, id, tc.status); err != nil {
				t.Fatal(err)
			}
			token := creationPause(t, x, id)
			if err := tc.submit(x, token); err != nil {
				t.Fatalf("submit: %v", err)
			}
			requireNothingCreated(t, x, id, tc.status, token)
		})
	}
}

// Two accepts of the same stale card: one closes it, the other finds nothing to close.
func TestTwoAcceptsOfAStaleCreationCardCloseItOnce(t *testing.T) {
	x := newExpireRig(t)
	id := x.task(t, cron.KindAgentJob, time.Now().Add(time.Hour))
	if _, err := x.pool.Exec(context.Background(), `UPDATE aura.scheduler_tasks SET status = 'cancelled' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	token := creationPause(t, x, id)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = x.r.SubmitAnswer(ownerCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: "yes"})
		})
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("accepts = %v, %v; want exactly one to close the card", errs[0], errs[1])
	}
	requireNothingCreated(t, x, id, "cancelled", token)
}
