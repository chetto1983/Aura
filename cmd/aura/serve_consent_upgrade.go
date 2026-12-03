package main

// serve_consent_upgrade.go finishes, at `aura serve` start, the agent_job consent upgrade that
// migration 0166 began (spec docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md,
// narrowed 2026-12-03). SQL could not do this part: closing a pause writes an answer through the
// Runner, and a notice is a push. Both halves are idempotent by their data, so the pass runs at
// every start and finds nothing to do after the first.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/cron"
)

// staleCreationPauseAnswer closes the creation pause of an agent_job 0166 cancelled. The model
// reads it in the conversation the task was asked for in.
const staleCreationPauseAnswer = "This task was cancelled when Aura was upgraded: an agent_job is now scheduled from its consent card. Ask the operator whether to schedule it again."

// consentUpgradeTimeout bounds the whole pass: it runs beside the daemon and must end on its own.
const consentUpgradeTimeout = 2 * time.Minute

// staleCreationPauseScan bounds one owner's pending pauses read; an owner has a handful.
const staleCreationPauseScan = 500

type upgradeNotifier interface {
	NotifyConsentUpgrade(ctx context.Context) (int, error)
}

type ownerPauseLister interface {
	ListPendingAllForIdentity(ctx context.Context, identityID string, limit int) ([]askuser.Pending, error)
}

type scheduledTaskReader interface {
	GetTask(ctx context.Context, id string) (cron.Task, error)
}

var (
	_ upgradeNotifier     = (*cron.Dispatch)(nil)
	_ ownerPauseLister    = (*askuser.Store)(nil)
	_ scheduledTaskReader = (*cron.Store)(nil)
)

// consentUpgradePass closes the stale creation pauses, then sends the upgrade notices.
type consentUpgradePass struct {
	notices    upgradeNotifier
	identities runtimeIdentityLister
	pauses     ownerPauseLister
	tasks      scheduledTaskReader
	closer     approvalPauseExpirer
}

func newConsentUpgradePass(chat *chatEnv, store *cron.Store, dispatch *cron.Dispatch) consentUpgradePass {
	return consentUpgradePass{notices: dispatch, identities: chat.identity, pauses: chat.pause, tasks: store, closer: chat.run}
}

// run is the pass. It logs what it could not do and returns: a later start retries it. The pauses
// close first, ahead of the approval-expiry sweep that would close them with a generic answer.
func (p consentUpgradePass) run(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, consentUpgradeTimeout)
	defer cancel()
	closed, err := p.closeStaleCreationPauses(ctx)
	if err != nil {
		slog.Warn("aura serve: consent upgrade: stale creation pauses left open", "closed", closed, "err", err)
	} else if closed > 0 {
		slog.Info("aura serve: consent upgrade: closed stale creation pauses", "count", closed)
	}
	notified, err := p.notices.NotifyConsentUpgrade(ctx)
	if err != nil {
		slog.Warn("aura serve: consent upgrade: notices left owed for the next start", "notified", notified, "err", err)
	} else if notified > 0 {
		slog.Info("aura serve: consent upgrade: told the operator about paused tasks", "count", notified)
	}
}

// closeStaleCreationPauses closes every open scheduled_task_approval pause whose agent_job is
// cancelled. 0166 cancelled the pending agent_jobs and left their pauses open; a pause of a task
// still waiting, or of a task that is gone, is left to the approval-expiry sweep.
func (p consentUpgradePass) closeStaleCreationPauses(ctx context.Context) (int, error) {
	closed := 0
	err := eachActiveIdentity(ctx, p.identities, func(ctx context.Context, owner string) error {
		pending, err := p.pauses.ListPendingAllForIdentity(ctx, owner, staleCreationPauseScan)
		if err != nil {
			return err
		}
		var errs []error
		for _, pause := range pending {
			taskID, ok := scheduledApprovalTask(pause.ResumeContext)
			if !ok {
				continue
			}
			task, err := p.tasks.GetTask(ctx, taskID)
			if errors.Is(err, cron.ErrTaskNotFound) {
				continue
			}
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if task.Kind != cron.KindAgentJob || task.Status != "cancelled" {
				continue
			}
			got, err := p.closer.ExpireApprovalPause(ctx, pause.ConversationID, taskID, staleCreationPauseAnswer)
			if err != nil {
				errs = append(errs, fmt.Errorf("close the creation pause of task %s: %w", taskID, err))
				continue
			}
			if got == cron.PauseClosedNow {
				closed++
			}
		}
		return errors.Join(errs...)
	})
	return closed, err
}

// scheduledApprovalTask is the task a scheduled-task approval pause asks about.
func scheduledApprovalTask(resumeContext json.RawMessage) (string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(resumeContext, &fields) != nil || approvaltext.RootString(fields, "type") != "scheduled_task_approval" {
		return "", false
	}
	taskID := approvaltext.RootString(fields, "task_id")
	return taskID, taskID != ""
}
