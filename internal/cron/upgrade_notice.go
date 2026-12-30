package cron

// upgrade_notice.go tells the operator once about each agent_job that migration 0166 paused for
// its consent (spec docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md,
// narrowed 2026-12-03). `aura serve` runs it at start, again while a notice reached nobody.
// Whether a notice is owed lives in the data, so a second start sends nothing.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// The upgrade notice's consent event: its kind (migration 0170), its source and its actor.
const (
	consentUpgradeNotified = "upgrade_notified"
	upgradeNoticeSource    = "upgrade"
	upgradeNoticeActor     = "aura"
)

// upgradeNoticeGoalRunes bounds a task's goal in the upgrade notice: one line of a chat message,
// long enough for the operator to recognise the task.
const upgradeNoticeGoalRunes = 160

// upgradeNoticePushTimeout bounds one task's push, so one hung channel cannot spend the whole
// attempt; the push runs inside the owner's transaction that holds the task's notice lock.
const upgradeNoticePushTimeout = 30 * time.Second

var errNoNoticeRoute = errors.New("no notifier for the upgrade notice")

// UpgradeNoticeStore finds the tasks an upgrade notice may be owed to and sends each one once;
// *Store satisfies it.
type UpgradeNoticeStore interface {
	ConsentPausedAgentJobs(ctx context.Context) ([]Task, error)
	NotifyUpgradeOnce(ctx context.Context, task Task, send func(context.Context) error) (bool, error)
}

var _ UpgradeNoticeStore = (*Store)(nil)

// NotifyConsentUpgrade sends each owed upgrade notice on its task's route and records it. It
// returns how many it recorded. A notice is pushed, never queued: a pending notification needs
// a run or a steer row to own it (0109), and a notice has neither. A notice that reached nobody
// and may still reach someone stays owed and comes back as an error, for the caller to retry.
// A task this process already pushed to is skipped even when its record failed, so a retry
// never pushes twice and a later start sends one duplicate at most. One task's error does not
// stop the others; the errors come back joined.
func (d *Dispatch) NotifyConsentUpgrade(ctx context.Context) (notified int, err error) {
	if d.deps.UpgradeNotices == nil {
		return 0, nil
	}
	tasks, err := d.deps.UpgradeNotices.ConsentPausedAgentJobs(ctx)
	if err != nil {
		return 0, fmt.Errorf("upgrade notices: %w", err)
	}
	var errs []error
	for _, task := range tasks {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		if _, settled := d.upgradeSettled.Load(task.ID); settled {
			continue
		}
		owned := identityctx.WithIdentityID(ctx, task.IdentityID)
		told, err := d.deps.UpgradeNotices.NotifyUpgradeOnce(owned, task, func(ctx context.Context) error {
			if err := d.tellUpgrade(ctx, task); err != nil {
				return err
			}
			d.upgradeSettled.Store(task.ID, true)
			return nil
		})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if told {
			notified++
		}
	}
	return notified, errors.Join(errs...)
}

// tellUpgrade pushes the notice the way a run's outcome is pushed, the origin channel first and
// then the task's route, and copies it into the conversation the task is told in. Route none
// sends nothing and copies nothing. It returns an error only for a notice no push reached that a
// retry could still deliver; a partial or permanent failure settles it, and is logged.
func (d *Dispatch) tellUpgrade(ctx context.Context, task Task) error {
	if task.NotifyRoute == string(RouteNone) {
		return nil
	}
	task = d.moveHome(ctx, task)
	text := upgradeNoticeText(task)
	pushCtx, cancel := context.WithTimeout(ctx, upgradeNoticePushTimeout)
	retry, undelivered := d.pushUpgradeNotice(pushCtx, task, text)
	cancel()
	d.copyUpgradeNotice(ctx, task, text, undelivered, retry)
	if retry {
		return undelivered
	}
	if undelivered != nil {
		slog.Warn("cron: upgrade notice recorded without reaching every account; the accounts it missed are not tried again",
			"task", task.ID, "route", task.NotifyRoute, "err", undelivered)
	}
	return nil
}

// pushUpgradeNotice pushes with no queue behind it. retry reports a notice that reached nobody
// for a reason a later attempt can fix: a channel or a tool not up yet, a network error.
func (d *Dispatch) pushUpgradeNotice(ctx context.Context, task Task, text string) (retry bool, undelivered error) {
	if d.originGate(task.IdentityID, task.OriginConversationID, task.NotifyRoute) {
		if recipients := telegramRecipients(task); len(recipients) > 0 {
			pushed := d.pushToEachRecipient(ctx, task, recipients, text, nil)
			if len(pushed.unowned) < len(recipients) {
				return pushed.landed == 0 && pushed.retryable(), pushed.misses()
			}
		} else if delivered, err := d.pushToOrigin(ctx, task, text, nil); delivered || err != nil {
			return err != nil && !permanent(err), err
		}
	}
	if d.deps.Notifier == nil {
		return true, errNoNoticeRoute
	}
	if err := d.deps.Notifier.Notify(ctx, NotifyRoute(task.NotifyRoute), text); err != nil {
		return !permanent(err), err
	}
	return false, nil
}

// misses names each account the push did not reach.
func (p recipientPushes) misses() error {
	errs := make([]error, 0, len(p.failed)+len(p.unowned))
	for _, miss := range p.failed {
		errs = append(errs, miss.err)
	}
	for _, account := range p.unowned {
		errs = append(errs, noChannelFor(account))
	}
	return errors.Join(errs...)
}

// retryable reports whether a retry could reach an account the push missed.
func (p recipientPushes) retryable() bool {
	return len(p.unowned) > 0 || slices.ContainsFunc(p.failed, func(miss failedPush) bool { return !permanent(miss.err) })
}

// copyUpgradeNotice writes the notice into the task's conversation once per process, where its
// person reads it: a stdout route pushes nowhere they look.
// A failed push is said so beside it, as on a run's record; one a retry may still deliver says so
// too, since the copy is not rewritten when it lands. It is Aura's own text, so it is recorded
// plain, not in a report's envelope. Best-effort, like a run's record.
func (d *Dispatch) copyUpgradeNotice(ctx context.Context, task Task, text string, undelivered error, retry bool) {
	if d.deps.ConversationRecorder == nil || task.OriginConversationID == "" {
		return
	}
	if _, copied := d.upgradeCopied.LoadOrStore(task.ID, true); copied {
		return
	}
	note := undeliveredNote(task, undelivered)
	if retry {
		note = fmt.Sprintf("\n\nNot delivered via %s yet, Aura will try again: %v", task.NotifyRoute, undelivered)
	}
	_ = d.whenAnswered(ctx, task, "", func(ctx context.Context, task Task) error {
		err := d.deps.ConversationRecorder.AppendAssistantTurn(ctx, task.OriginConversationID, "upgrade:"+task.ID, scheduledRecordText(task, text+note))
		if err != nil {
			slog.Warn("cron: could not record the upgrade notice in the task's conversation",
				"task", task.ID, "conversation", task.OriginConversationID, "err", err)
		}
		return err
	})
}

// upgradeNoticeText is the operator's notice: which task stopped, why, and the way back.
func upgradeNoticeText(task Task) string {
	return fmt.Sprintf("Il task «%s» è fermo dall'aggiornamento di Aura: ora un task programmato fa solo le azioni che approvi sulla sua card. "+
		"Per riattivarlo chiedi ad Aura in chat di programmarlo di nuovo, poi annulla questo.", upgradeNoticeGoal(task))
}

// upgradeNoticeGoal is the task's goal cut to one chat line. A goal is text someone else may
// have written, so a control or formatting rune cannot shape the notice.
func upgradeNoticeGoal(task Task) string {
	var payload struct {
		Goal string `json:"goal"`
	}
	_ = json.Unmarshal(task.Payload, &payload)
	goal := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, payload.Goal)), " ")
	if goal == "" {
		return shortID(task.ID)
	}
	if cut := utf8cut.RunePrefix(goal, upgradeNoticeGoalRunes); cut != goal {
		return cut + "…"
	}
	return goal
}

// ConsentPausedAgentJobs lists the agent_jobs paused for their consent whose owner is an
// identity not deactivated, across owners.
func (s *Store) ConsentPausedAgentJobs(ctx context.Context) ([]Task, error) {
	rows, err := s.q.ListConsentPausedAgentJobs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list consent-paused agent_jobs: %w", err)
	}
	tasks := make([]Task, len(rows))
	for i, row := range rows {
		tasks[i] = taskFromRow(row)
	}
	return tasks, nil
}

// NotifyUpgradeOnce runs send for a task whose upgrade notice is owed, then records the
// upgrade_notified event, in one transaction bound to the task's owner while it holds the task's
// notice lock. It reports false, sending nothing, when no notice is owed or another start holds
// the lock. A send error records nothing, so the notice stays owed. A crash between the send and
// the commit costs one duplicate notice at the next start, which is better than a lost one.
func (s *Store) NotifyUpgradeOnce(ctx context.Context, task Task, send func(context.Context) error) (bool, error) {
	id, err := db.ParseUUID("task", task.ID)
	if err != nil {
		return false, fmt.Errorf("upgrade notice: %w", err)
	}
	owner, err := db.ParseUUID("task owner", task.IdentityID)
	if err != nil {
		return false, fmt.Errorf("upgrade notice of task %s: %w", task.ID, err)
	}
	told := false
	err = db.WithIdentityTx(ctx, s.pool, task.IdentityID, func(q *sqlc.Queries) error {
		if locked, err := q.TryLockUpgradeNotice(ctx, id); err != nil || !locked {
			return err
		}
		if owed, err := q.UpgradeNoticeOwed(ctx, id); err != nil || !owed {
			return err
		}
		if err := send(ctx); err != nil {
			return err
		}
		told = true
		return q.InsertConsentEvent(ctx, sqlc.InsertConsentEventParams{
			TaskID: id, IdentityID: owner, Kind: consentUpgradeNotified,
			Source: upgradeNoticeSource, Actor: upgradeNoticeActor,
		})
	})
	if err != nil {
		return false, fmt.Errorf("upgrade notice of task %s: %w", task.ID, err)
	}
	return told, nil
}
