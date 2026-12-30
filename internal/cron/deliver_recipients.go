package cron

// deliver_recipients.go: a Telegram task that names its recipients pushes to each of them
// (docs/superpowers/specs/2026-10-28-telegram-push-recipients-design.md, R3-R5), and a push
// queued for later is queued once per recipient, so a retry never reaches a phone that
// already has it.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
)

// telegramRecipients are the Telegram accounts a task's pushes reach, each once. Only a
// notify=telegram task names them; none means the identity's account seen last (R6).
func telegramRecipients(task Task) []int64 {
	if task.NotifyRoute != string(RouteTelegram) {
		return nil
	}
	var distinct []int64
	for _, account := range task.TelegramRecipients {
		if !slices.Contains(distinct, account) {
			distinct = append(distinct, account)
		}
	}
	return distinct
}

// deliverToRecipients pushes a live task's text to each recipient on its own. A failure a
// retry can fix queues a failed row for that account only; a permanent one, an account no
// longer linked or a bot it blocked, queues nothing. When no channel could push to any of
// them it returns handled=false, so the route chain handles it as for any Telegram push.
// The joined errors name each account the push did not reach. buttons go with each push, and with
// each retry it queues.
func (d *Dispatch) deliverToRecipients(ctx context.Context, task Task, recipients []int64, runID, text string, buttons []NoticeButton) (handled bool, undelivered error) {
	pushed := d.pushToEachRecipient(ctx, task, recipients, text, buttons)
	if len(pushed.unowned) == len(recipients) {
		return false, nil
	}
	again := false
	for _, miss := range pushed.failed {
		if !permanent(miss.err) {
			again = d.queueRecipientRetry(ctx, task, miss.account, runID, text, buttons, miss.err) || again
		}
	}
	// The channel stopped part way through (a token swap): retry the accounts it did not
	// reach, never the ones it did.
	for _, account := range pushed.unowned {
		again = d.queueRecipientRetry(ctx, task, account, runID, text, buttons, noChannelFor(account)) || again
	}
	if again && pushed.landed == 0 {
		return true, triedAgain{pushed.misses()}
	}
	return true, pushed.misses()
}

// recipientPushes sorts one push to each recipient: how many landed, the accounts whose push
// failed, and the accounts no channel could push to.
type recipientPushes struct {
	landed  int
	failed  []failedPush
	unowned []int64
}

type failedPush struct {
	account int64
	err     error
}

func (d *Dispatch) pushToEachRecipient(ctx context.Context, task Task, recipients []int64, text string, buttons []NoticeButton) recipientPushes {
	var pushed recipientPushes
	for _, account := range recipients {
		delivered, err := d.pushTelegram(ctx, task.IdentityID, account, text, buttons)
		switch {
		case delivered:
			pushed.landed++
		case err == nil:
			pushed.unowned = append(pushed.unowned, account)
		default:
			pushed.failed = append(pushed.failed, failedPush{account: account, err: err})
		}
	}
	return pushed
}

// misses names each account the push did not reach. When it reached another, the person was told all
// the same: the error is a partlyDelivered.
func (p recipientPushes) misses() error {
	errs := make([]error, 0, len(p.failed)+len(p.unowned))
	for _, miss := range p.failed {
		errs = append(errs, miss.err)
	}
	for _, account := range p.unowned {
		errs = append(errs, noChannelFor(account))
	}
	if len(errs) > 0 && p.landed > 0 {
		return partlyDelivered{errors.Join(errs...)}
	}
	return errors.Join(errs...)
}

// partlyDelivered is a push that reached some of the accounts it was for.
type partlyDelivered struct{ err error }

func (p partlyDelivered) Error() string { return p.err.Error() }
func (p partlyDelivered) Unwrap() error { return p.err }

// triedAgain is a push that reached nobody and is not over: a later try may still reach the person.
type triedAgain struct{ err error }

func (t triedAgain) Error() string { return t.err.Error() }
func (t triedAgain) Unwrap() error { return t.err }

func noChannelFor(account int64) error {
	return fmt.Errorf("telegram account %d: no channel could push", account)
}

// queueRecipientRetry says whether the retry is in the queue.
func (d *Dispatch) queueRecipientRetry(ctx context.Context, task Task, account int64, runID, text string, buttons []NoticeButton, cause error) bool {
	if err := d.insertPendingNotificationFor(ctx, task, account, runID, text, buttons, time.Now().UTC(), "failed", cause.Error()); err != nil {
		slog.Warn("persist failed Telegram recipient notification", "task", task.ID, "run", runID, "account", account, "err", err)
		return false
	}
	return d.deps.NotificationStore != nil
}

// queueRetry puts a push that failed with cause in the queue, and returns cause, a triedAgain once it is
// there.
func (d *Dispatch) queueRetry(ctx context.Context, task Task, runID, text string, buttons []NoticeButton, cause error) error {
	if err := d.insertPendingNotification(ctx, task, runID, text, buttons, time.Now().UTC(), "failed", cause.Error()); err != nil {
		slog.Warn("persist failed scheduler notification", "task", task.ID, "run", runID, "err", err)
		return cause
	}
	if d.deps.NotificationStore == nil {
		return cause
	}
	return triedAgain{cause}
}

// permanent reports a push error no retry can fix. The channel marks it by answering
// Permanent() true (channels.TelegramAccountDeliverer), so cron imports neither channels nor
// telegram.
func permanent(err error) bool {
	var p interface{ Permanent() bool }
	return errors.As(err, &p) && p.Permanent()
}

// insertPendingNotification queues a push for the sweep: one row per Telegram recipient the
// task names, so each account is retried alone (spec R4), else one row. Each row keeps buttons.
func (d *Dispatch) insertPendingNotification(ctx context.Context, task Task, runID, body string, buttons []NoticeButton, notifyAfter time.Time, status, lastErr string) error {
	recipients := telegramRecipients(task)
	if len(recipients) == 0 {
		return d.insertPendingNotificationFor(ctx, task, 0, runID, body, buttons, notifyAfter, status, lastErr)
	}
	var errs []error
	for _, account := range recipients {
		errs = append(errs, d.insertPendingNotificationFor(ctx, task, account, runID, body, buttons, notifyAfter, status, lastErr))
	}
	return errors.Join(errs...)
}

// deferPending queues a deferred notice, one row per recipient. It returns the task narrowed to the
// recipients whose row could not be written, and whether every row landed: the caller tells those
// recipients now, and the ones whose row landed once, when the window ends.
func (d *Dispatch) deferPending(ctx context.Context, task Task, runID, body string, buttons []NoticeButton, notifyAfter time.Time) (Task, bool) {
	recipients := telegramRecipients(task)
	if len(recipients) == 0 {
		return task, d.insertPendingNotificationFor(ctx, task, 0, runID, body, buttons, notifyAfter, "pending", "") == nil
	}
	var failed []int64
	for _, account := range recipients {
		if err := d.insertPendingNotificationFor(ctx, task, account, runID, body, buttons, notifyAfter, "pending", ""); err != nil {
			slog.Error("persist deferred scheduler notification, delivering now", "task", task.ID, "run", runID, "account", account, "err", err)
			failed = append(failed, account)
		}
	}
	task.TelegramRecipients = failed
	return task, len(failed) == 0
}

func (d *Dispatch) insertPendingNotificationFor(ctx context.Context, task Task, telegramUserID int64, runID, body string, buttons []NoticeButton, notifyAfter time.Time, status, lastErr string) error {
	if d.deps.NotificationStore == nil {
		return nil
	}
	_, err := d.deps.NotificationStore.InsertPendingNotification(ctx, InsertPendingNotificationParams{
		RunID:          runID,
		NotifyRoute:    task.NotifyRoute,
		Body:           body,
		NotifyAfter:    notifyAfter,
		LastError:      lastErr,
		Status:         status,
		IdentityID:     task.IdentityID,
		TelegramUserID: telegramUserID,
		Buttons:        buttons,
	})
	return err
}
