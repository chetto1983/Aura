package cron

// upgrade_notice.go tells the operator once about each agent_job that migration 0166 paused for
// its consent (spec docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md,
// narrowed 2026-12-03). `aura serve` runs it once at start. Whether a notice is owed lives in the
// data, so a second start sends nothing.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/identityctx"
)

// The upgrade notice's consent event: its kind (migration 0170), its source and its actor.
const (
	consentUpgradeNotified = "upgrade_notified"
	upgradeNoticeSource    = "upgrade"
	upgradeNoticeActor     = "aura"
)

// upgradeNoticeGoalRunes is the length of a task's summary on its old approval card
// (tools.taskSummaryMaxRunes), which cron cannot import.
const upgradeNoticeGoalRunes = 160

var errNoNoticeRoute = errors.New("no notifier for the upgrade notice")

// UpgradeNoticeStore finds the tasks an upgrade notice may be owed to and sends each one once;
// *Store satisfies it.
type UpgradeNoticeStore interface {
	ConsentPausedAgentJobs(ctx context.Context) ([]Task, error)
	NotifyUpgradeOnce(ctx context.Context, task Task, send func(context.Context) error) (bool, error)
}

var _ UpgradeNoticeStore = (*Store)(nil)

// NotifyConsentUpgrade sends each owed upgrade notice on its task's route and records it. It
// returns how many it recorded. A notice that could not be delivered is not recorded and stays
// owed for the next start: a pending notification needs a run or a steer row to own it (0109),
// and a notice has neither. One task's error does not stop the others; the errors come back
// joined.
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
		owned := identityctx.WithIdentityID(ctx, task.IdentityID)
		told, err := d.deps.UpgradeNotices.NotifyUpgradeOnce(owned, task, func(ctx context.Context) error {
			return d.tellUpgrade(ctx, task)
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

// tellUpgrade delivers the notice the way a run's outcome is delivered: the origin channel
// first, then the task's route, and a copy in the conversation the task answers in. Route none
// sends nothing.
func (d *Dispatch) tellUpgrade(ctx context.Context, task Task) error {
	if task.NotifyRoute == string(RouteNone) {
		return nil
	}
	text := upgradeNoticeText(task)
	handled, undelivered := d.deliverToOrigin(ctx, task, "", text)
	if undelivered != nil {
		return undelivered
	}
	if !handled {
		if d.deps.Notifier == nil {
			return errNoNoticeRoute
		}
		if err := d.deps.Notifier.Notify(ctx, NotifyRoute(task.NotifyRoute), text); err != nil {
			return err
		}
	}
	d.recordUpgradeNotice(ctx, task, text)
	return nil
}

// recordUpgradeNotice writes the notice into the task's conversation, where an operator who
// scheduled it from the cockpit reads it: a stdout route pushes nowhere they look. It is Aura's
// own text, so it is recorded plain, not in a report's envelope. Best-effort, like a run's record.
func (d *Dispatch) recordUpgradeNotice(ctx context.Context, task Task, text string) {
	if d.deps.ConversationRecorder == nil || task.OriginConversationID == "" {
		return
	}
	if err := d.deps.ConversationRecorder.AppendAssistantTurn(ctx, task.OriginConversationID, scheduledRecordText(task, text)); err != nil {
		slog.Warn("cron: could not record the upgrade notice in the task's conversation",
			"task", task.ID, "conversation", task.OriginConversationID, "err", err)
	}
}

// upgradeNoticeText is the operator's notice: which task stopped, why, and the way back.
func upgradeNoticeText(task Task) string {
	return fmt.Sprintf("Il task «%s» è fermo dall'aggiornamento di Aura: ora un task programmato fa solo le azioni che approvi sulla sua card. "+
		"Per riattivarlo chiedi ad Aura in chat di programmarlo di nuovo, poi annulla questo.", upgradeNoticeGoal(task))
}

// upgradeNoticeGoal is the task's goal on one line, cut as its approval card cut it. A goal is
// text someone else may have written, so a control or formatting rune cannot shape the notice.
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
	if runes := []rune(goal); len(runes) > upgradeNoticeGoalRunes {
		return string(runes[:upgradeNoticeGoalRunes]) + "…"
	}
	return goal
}

// ConsentPausedAgentJobs lists the agent_jobs paused for their consent whose owner is an
// identity, across owners.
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
