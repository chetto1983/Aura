package main

// serve_consent_upgrade.go finishes, at `aura serve` start, the agent_job consent upgrade that
// migration 0166 began (spec docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md,
// narrowed 2026-12-03). SQL could not do this part: closing a pause writes an answer through the
// Runner, and a notice is a push. Both halves are idempotent by their data, so they run at every
// start and find nothing to do after the first.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/cron"
)

// staleCreationPauseAnswer closes the creation pause of an agent_job 0166 cancelled. The model
// reads it in the conversation the task was asked for in.
const staleCreationPauseAnswer = "This task was cancelled when Aura was upgraded: an agent_job is now scheduled from its consent card. Ask the operator whether to schedule it again."

// consentUpgradeTimeout bounds one attempt of the notices, and the pause close the boot waits
// for: both must end on their own.
const consentUpgradeTimeout = 2 * time.Minute

// The notices are tried again while an attempt leaves one owed, a minute apart, for about ten
// minutes. A WhatsApp or email notice rides an MCP sidecar that StartReconnect mounts beside the
// boot, so the first attempt can run before the route exists; at the next start it would lose
// the same race.
const (
	consentUpgradeAttempts   = 10
	consentUpgradeRetryDelay = time.Minute
)

// consentUpgradeStopJoin bounds the drain's wait for the notices; a stop cancels their push.
const consentUpgradeStopJoin = 5 * time.Second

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
	retryDelay time.Duration
	stop       chan struct{}
	stopOnce   sync.Once
	wg         sync.WaitGroup
}

func newConsentUpgradePass(chat *chatEnv, store *cron.Store, dispatch *cron.Dispatch) *consentUpgradePass {
	return &consentUpgradePass{notices: dispatch, identities: chat.identity, pauses: chat.pause, tasks: store, closer: chat.run,
		retryDelay: consentUpgradeRetryDelay, stop: make(chan struct{})}
}

// closeStalePauses runs at boot before the approval-expiry sweep's first pass, which would close
// the same pauses with a generic answer. It is database work, bounded, and logs what it left open.
func (p *consentUpgradePass) closeStalePauses(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, consentUpgradeTimeout)
	defer cancel()
	closed, err := p.closeStaleCreationPauses(ctx)
	if err != nil {
		slog.Warn("aura serve: consent upgrade: stale creation pauses left open", "closed", closed, "err", err)
	} else if closed > 0 {
		slog.Info("aura serve: consent upgrade: closed stale creation pauses", "count", closed)
	}
}

// Start sends the notices beside the boot, so a failure never holds or stops it. Stop ends them.
func (p *consentUpgradePass) Start(ctx context.Context) {
	p.wg.Go(func() {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			select {
			case <-p.stop:
				cancel()
			case <-ctx.Done():
			}
		}()
		p.run(ctx)
	})
}

// Stop cancels the notices and joins them under a bounded wait, like the sweepers. Idempotent,
// and safe when Start was never called.
func (p *consentUpgradePass) Stop() {
	if p == nil {
		return
	}
	p.stopOnce.Do(func() { close(p.stop) })
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(consentUpgradeStopJoin):
	}
}

// run sends the notices, again while an attempt leaves one owed. The notices are idempotent by
// their data, so a retry sends only what is still owed. It logs what it could not send and
// returns; a later start sends the rest.
func (p *consentUpgradePass) run(ctx context.Context) {
	for attempt := 1; !p.attempt(ctx) && attempt < consentUpgradeAttempts; attempt++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(p.retryDelay):
		}
	}
}

// attempt reports whether no notice is left owed for a retry to send.
func (p *consentUpgradePass) attempt(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, consentUpgradeTimeout)
	defer cancel()
	notified, err := p.notices.NotifyConsentUpgrade(ctx)
	if err != nil {
		slog.Warn("aura serve: consent upgrade: notices still owed", "notified", notified, "err", err)
	} else if notified > 0 {
		slog.Info("aura serve: consent upgrade: told the operator about paused tasks", "count", notified)
	}
	return err == nil
}

// closeStaleCreationPauses closes every open scheduled_task_approval pause whose agent_job is
// cancelled. 0166 cancelled the pending agent_jobs and left their pauses open; a pause of a task
// still waiting, or of a task that is gone, is left to the approval-expiry sweep.
func (p *consentUpgradePass) closeStaleCreationPauses(ctx context.Context) (int, error) {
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
