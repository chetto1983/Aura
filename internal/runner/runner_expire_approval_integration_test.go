//go:build db_integration

package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/messagedrafts"
)

type expireRig struct {
	r      *Runner
	pool   *pgxpool.Pool
	pauses *askuser.Store
	convs  *conversations.Store
	conv   string
}

func newExpireRig(t *testing.T) expireRig {
	t.Helper()
	pool := migratedRunnerPool(t)
	r, convStore, pauseStore := newIntegrationRunner(t, pool, agenttest.NewFakeClient())
	r.messageDrafts = messagedrafts.NewStore(pool)
	return expireRig{r: r, pool: pool, pauses: pauseStore, convs: convStore, conv: newIntegrationConversation(t, pool, convStore)}
}

// task inserts a task of kind awaiting approval in the rig's conversation, due at next.
func (x expireRig) task(t *testing.T, kind cron.TaskKind, next time.Time) string {
	t.Helper()
	task, err := cron.New(x.pool).CreateTask(context.Background(), cron.CreateTaskParams{
		Kind: kind, Spec: cron.ScheduleSpec{Kind: cron.KindAt, RunAt: next, TZ: "Europe/Rome"},
		Payload: []byte(`{"goal":"g"}`), NextRunAt: next, NotifyRoute: string(cron.RouteStdout),
		Status: "pending_approval", IdentityID: localIdentityID, OriginConversationID: x.conv,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	t.Cleanup(func() {
		_, _ = x.pool.Exec(context.Background(), `DELETE FROM aura.scheduler_tasks WHERE id = $1`, task.ID)
	})
	return task.ID
}

func (x expireRig) pause(t *testing.T, resume string) string {
	t.Helper()
	token := uuid.NewString()
	if err := x.pauses.Insert(ownerCtx(), askuser.InsertParams{
		Token: token, ConversationID: x.conv, Kind: "approval", Question: "Approve?", Priority: 90,
		ToolCallID: "call-" + token[:8], ResumeContext: json.RawMessage(resume),
	}); err != nil {
		t.Fatalf("insert pause: %v", err)
	}
	return token
}

func (x expireRig) pending(t *testing.T) []askuser.Pending {
	t.Helper()
	pending, err := x.pauses.ListPending(ownerCtx(), x.conv)
	if err != nil {
		t.Fatalf("list pending: %v", err)
	}
	return pending
}

// scheduledDraft parks a due message draft behind its review pause.
func (x expireRig) scheduledDraft(t *testing.T, taskID string, sendAt time.Time) messagedrafts.Draft {
	t.Helper()
	draft, err := x.r.messageDrafts.Create(ownerCtx(), messagedrafts.DraftInput{
		IdentityID: localIdentityID, ConversationID: x.conv, ToolCallID: "call-" + taskID,
		Target:             messagedrafts.Target{Recipe: "recipe:whatsapp", Tool: "send_message"},
		RegisteredToolName: "whatsapp__send_message",
		OriginalArgs:       json.RawMessage(`{"recipient":"10000000000","message":"hello"}`),
		// From sendAt, not a second time.Now(): Postgres keeps microseconds, so two calls in the
		// same one stored equal times and broke message_drafts_send_at_chk (expires_at > send_at).
		ExpiresAt: sendAt.Add(time.Hour), ScheduledTaskID: taskID, SendAt: sendAt,
	})
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	asOwner(t, x.pool, localIdentityID, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE aura.message_drafts SET send_at = now() - interval '1 second' WHERE id = $1`, draft.ID)
		return err
	})
	t.Cleanup(func() {
		asOwner(t, x.pool, localIdentityID, func(tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), `DELETE FROM aura.message_drafts WHERE id = $1`, draft.ID)
			return err
		})
	})
	return draft
}

func TestExpireApprovalPauseClosesTheTasksPause(t *testing.T) {
	t.Run("a scheduled-task approval", func(t *testing.T) {
		x := newExpireRig(t)
		id := x.task(t, cron.KindAgentJob, time.Now().Add(-time.Minute))
		x.pause(t, `{"type":"scheduled_task_approval","task_id":"`+id+`"}`)
		closed, err := x.r.ExpireApprovalPause(ownerCtx(), x.conv, id, "it lapsed")
		if err != nil || closed != cron.PauseClosedNow || len(x.pending(t)) != 0 {
			t.Fatalf("closed %v, %v, pending %d", closed, err, len(x.pending(t)))
		}
	})
	t.Run("a message review", func(t *testing.T) {
		x := newExpireRig(t)
		id := x.task(t, cron.KindMessage, time.Now().Add(time.Hour))
		draft := x.scheduledDraft(t, id, time.Now().Add(time.Hour))
		x.pause(t, `{"type":"message_draft","draft_id":"`+draft.ID+`","task_id":"`+id+`"}`)
		if closed, err := x.r.ExpireApprovalPause(ownerCtx(), x.conv, id, "it lapsed"); err != nil || closed != cron.PauseClosedNow {
			t.Fatalf("closed %v, %v", closed, err)
		}
		if got, _ := x.r.messageDrafts.Get(ownerCtx(), localIdentityID, draft.ID); got.Status != messagedrafts.StatusExpired || len(x.pending(t)) != 0 {
			t.Fatalf("draft %s, pending %d", got.Status, len(x.pending(t)))
		}
	})
	// The consent upgrade's stale pass (cmd/aura/serve_consent_upgrade.go): 0166 cancelled the
	// task and left its creation pause open.
	t.Run("the creation pause of a cancelled agent_job", func(t *testing.T) {
		x := newExpireRig(t)
		id := x.task(t, cron.KindAgentJob, time.Now().Add(time.Hour))
		if _, err := x.pool.Exec(context.Background(), `UPDATE aura.scheduler_tasks SET status = 'cancelled' WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		token := x.pause(t, `{"type":"scheduled_task_approval","task_id":"`+id+`"}`)
		const answer = "This task was cancelled when Aura was upgraded."
		if closed, err := x.r.ExpireApprovalPause(ownerCtx(), x.conv, id, answer); err != nil || closed != cron.PauseClosedNow {
			t.Fatalf("closed %v, %v", closed, err)
		}
		var action, content string
		asOwner(t, x.pool, localIdentityID, func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), `SELECT resumed_answer->>'action', resumed_answer->>'content'
				FROM aura.paused_states WHERE token = $1`, token).Scan(&action, &content)
		})
		if action != askuser.ActionDecline || content != answer || len(x.pending(t)) != 0 {
			t.Fatalf("answer %s %q, pending %d; want a decline carrying the answer", action, content, len(x.pending(t)))
		}
		if closed, err := x.r.ExpireApprovalPause(ownerCtx(), x.conv, id, answer); err != nil || closed != cron.PauseNone {
			t.Fatalf("second close: %v, %v; want nothing left to close", closed, err)
		}
	})
	t.Run("no pause, then an accepted message review", func(t *testing.T) {
		x := newExpireRig(t)
		id := x.task(t, cron.KindMessage, time.Now().Add(time.Hour))
		if closed, err := x.r.ExpireApprovalPause(ownerCtx(), x.conv, id, "it lapsed"); err != nil || closed != cron.PauseNone {
			t.Fatalf("no pause: %v, %v", closed, err)
		}
		draft := x.scheduledDraft(t, id, time.Now().Add(time.Hour))
		token := x.pause(t, `{"type":"message_draft","draft_id":"`+draft.ID+`","task_id":"`+id+`"}`)
		if err := x.pauses.MarkResumed(ownerCtx(), token, askuser.ResumeAnswer{Action: askuser.ActionAccept, Content: "yes"}); err != nil {
			t.Fatalf("answer: %v", err)
		}
		if closed, err := x.r.ExpireApprovalPause(ownerCtx(), x.conv, id, "it lapsed"); err != nil || closed != cron.PauseAnswered {
			t.Fatalf("accepted: %v, %v", closed, err)
		}
	})
	// No hook activates an agent_job any more (2026-12-03), so an accept an earlier Aura recorded
	// on its creation pause leaves nothing in flight.
	t.Run("a pre-upgrade accepted creation pause", func(t *testing.T) {
		x := newExpireRig(t)
		id := x.task(t, cron.KindAgentJob, time.Now().Add(-time.Minute))
		token := x.pause(t, `{"type":"scheduled_task_approval","task_id":"`+id+`"}`)
		if err := x.pauses.MarkResumed(ownerCtx(), token, askuser.ResumeAnswer{Action: askuser.ActionAccept, Content: "yes"}); err != nil {
			t.Fatalf("answer: %v", err)
		}
		if closed, err := x.r.ExpireApprovalPause(ownerCtx(), x.conv, id, "it lapsed"); err != nil || closed != cron.PauseNone {
			t.Fatalf("pre-upgrade accept: %v, %v; want nothing in flight", closed, err)
		}
	})
}

// The lapsed pass's closer and messages, over the runner and the stores.
type runnerCloser struct{ r *Runner }

func (c runnerCloser) CloseLapsedApproval(ctx context.Context, task cron.Task, answer string) (cron.PauseClosed, error) {
	return c.r.ExpireApprovalPause(ctx, task.OriginConversationID, task.ID, answer)
}

type storeMessages struct {
	drafts *messagedrafts.Store
	tasks  *cron.Store
}

func (m storeMessages) ApprovedForTask(ctx context.Context, owner, task string) (bool, error) {
	return m.drafts.ApprovedForTask(ctx, owner, task)
}
func (m storeMessages) ActivateReviewedMessage(ctx context.Context, owner, task string) error {
	return m.tasks.ActivateReviewedMessage(ctx, owner, task)
}
func (m storeMessages) ExpireForTask(ctx context.Context, owner, task string) error {
	return m.drafts.ExpireForTask(ctx, owner, task)
}

type interruptedOriginAppend struct{ store *conversations.Store }

func (f interruptedOriginAppend) AppendAssistantTurnTx(ctx context.Context, q *sqlc.Queries, conversationID, deliveryKey, text string) error {
	if err := f.store.AppendAssistantTurnTx(ctx, q, conversationID, deliveryKey, text); err != nil {
		return err
	}
	return errors.New("interrupted before committing expiry")
}

type replacementHome string

func (replacementHome) ConversationExists(context.Context, string, string) (bool, error) {
	return false, nil
}

func (h replacementHome) MainConversation(context.Context, string) (string, error) {
	return string(h), nil
}

func (replacementHome) ConversationListed(context.Context, string, string) (bool, error) {
	return false, nil
}

func (replacementHome) KeepChannelThread(context.Context, string, string) (bool, error) {
	return false, nil
}

func (replacementHome) CreateTaskConversation(context.Context, string, string) (string, error) {
	return "", errors.New("an expiry opens no conversation")
}

// stdoutNotifier delivers every notice, as the stdout route does.
type stdoutNotifier struct{}

func (stdoutNotifier) Notify(context.Context, cron.NotifyRoute, string) error { return nil }
func (stdoutNotifier) Destination(context.Context, cron.NotifyRoute) (string, error) {
	return "", nil
}

func TestAnUnapprovedMessageIsReportedAndSettles(t *testing.T) {
	t.Run("original conversation", func(t *testing.T) { requireExpiryRecovery(t, false) })
	t.Run("replacement conversation", func(t *testing.T) { requireExpiryRecovery(t, true) })
}

func requireExpiryRecovery(t *testing.T, replace bool) {
	t.Helper()
	x := newExpireRig(t)
	id := x.task(t, cron.KindMessage, time.Now().Add(-time.Minute))
	draft := x.scheduledDraft(t, id, time.Now().Add(time.Hour))
	x.pause(t, `{"type":"message_draft","draft_id":"`+draft.ID+`","task_id":"`+id+`"}`)
	store := cron.New(x.pool)
	deps := cron.DispatchDeps{
		Store: store, Notifier: stdoutNotifier{},
		LapsedOrigin:      interruptedOriginAppend{x.convs},
		LapsedPauseCloser: runnerCloser{r: x.r},
		LapsedMessages:    storeMessages{drafts: x.r.messageDrafts, tasks: store},
	}
	home := x.conv
	if replace {
		home = newIntegrationConversation(t, x.pool, x.convs)
		deps.TaskConversations = replacementHome(home)
	}
	if err := cron.NewDispatch(nil, deps).ExpireLapsedApprovals(ownerCtx()); err != nil {
		t.Fatal(err)
	}
	task, err := store.GetTask(ownerCtx(), id)
	if err != nil || task.Status != "pending_approval" || task.OriginConversationID != x.conv {
		t.Fatalf("interrupted expiry: status %q, origin %q, %v", task.Status, task.OriginConversationID, err)
	}
	runs, err := store.ListRunsForTask(ownerCtx(), id, 10, 0)
	if err != nil || len(runs) != 0 {
		t.Fatalf("partial runs after rollback: %v, %v", runs, err)
	}
	deps.LapsedOrigin = x.convs
	for range 2 {
		if err := cron.NewDispatch(nil, deps).ExpireLapsedApprovals(ownerCtx()); err != nil {
			t.Fatal(err)
		}
	}
	task, err = store.GetTask(ownerCtx(), id)
	if err != nil || task.Status != "cancelled" || task.OriginConversationID != home {
		t.Fatalf("retried expiry: status %q, origin %q, %v", task.Status, task.OriginConversationID, err)
	}
	turns, err := x.convs.LoadDisplayTurns(ownerCtx(), home)
	if err != nil {
		t.Fatal(err)
	}
	var notices int
	for _, turn := range turns {
		if turn.Message.Role == "assistant" && strings.HasPrefix(turn.Message.Content, "[Scheduled task message "+id+"]\n\nmessage for") &&
			strings.Contains(turn.Message.Content, "was not approved in time and did not run") {
			notices++
		}
	}
	if notices != 1 {
		t.Fatalf("expected one committed expiry notice, got %d", notices)
	}
	if n := countRows(t, x.pool, `SELECT count(*) FROM aura.conversation_turns WHERE conversation_id=$1
		AND content LIKE '%was not approved in time and did not run%'
		AND delivery_key IN (SELECT 'run:' || id FROM aura.agent_job_runs)`, home); n != 1 {
		t.Fatal("the expiry notice does not carry its run's delivery key")
	}
	got, err := x.r.messageDrafts.Get(ownerCtx(), localIdentityID, draft.ID)
	if err != nil || got.Status != messagedrafts.StatusExpired {
		t.Fatalf("draft = %v, %v; want expired and kept", got.Status, err)
	}
	if len(x.pending(t)) != 0 {
		t.Fatal("the review pause is still pending")
	}
	listed, err := x.r.ListMessageDrafts(ownerCtx(), x.conv)
	if err != nil || len(listed) != 0 {
		t.Fatalf("listed drafts = %d, %v", len(listed), err)
	}
}
