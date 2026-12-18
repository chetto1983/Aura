package handlers

import (
	"context"
	"errors"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
)

// mailAlertMaxDuration ends a tick before the next one starts, five minutes on.
const mailAlertMaxDuration = 4 * time.Minute

var errMailAlertUnconfigured = errors.New("the mail alerts have no mail mount to read")

// MailAlerts runs one identity's tick. The live *mailalert.Watch satisfies it.
type MailAlerts interface {
	Tick(ctx context.Context, identityID string) (mailalert.Outcome, error)
}

// MailAlertHandler runs a person's important-mail alerts
// (docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md).
type MailAlertHandler struct {
	Watch MailAlerts
}

// Meta declares the kind. A missed tick is not caught up: the next one reads the same two days.
func (MailAlertHandler) Meta() HandlerMeta {
	return HandlerMeta{Kind: KindMailAlert, MaxDuration: mailAlertMaxDuration}
}

// Run tells the alert, and returns the tick's counts to the run's ledger. A failure stays on that
// ledger alone: an outage would otherwise push one failure every five minutes.
func (h MailAlertHandler) Run(ctx context.Context, job Job) (string, error) {
	if h.Watch == nil {
		return "", quietAlertError{errMailAlertUnconfigured}
	}
	out, err := h.Watch.Tick(ctx, identityctx.IdentityID(ctx))
	offerAnswers(job, out)
	tellAlert(job, out.Notice)
	if err != nil {
		return out.Summary, quietAlertError{err}
	}
	return out.Summary, nil
}

// tellAlert pushes the notice as plain text and records it framed: it holds a sender's name and
// subject, and the record is what the agent reads on later turns. A quiet tick tells nothing, so
// neither fires every five minutes.
func tellAlert(job Job, notice string) {
	if job.Tell == nil {
		return
	}
	record := ""
	if notice != "" {
		record = agent.FrameUntrustedPromptContent(agent.WatchRecordSource, notice)
	}
	job.Tell(notice, record)
}

// offerAnswers sets the alert's answer buttons, so the person can say whether it was worth telling.
func offerAnswers(job Job, out mailalert.Outcome) {
	if job.Offer == nil || out.Notice == "" || len(out.Buttons) == 0 {
		return
	}
	buttons := make([]Button, len(out.Buttons))
	for i, b := range out.Buttons {
		buttons[i] = Button(b)
	}
	job.Offer(buttons)
}

// quietAlertError is a failed tick that stays off the push and the record.
type quietAlertError struct{ err error }

func (e quietAlertError) Error() string { return e.err.Error() }

func (e quietAlertError) Unwrap() error { return e.err }

// SuppressSchedulerNotification keeps the failure out of the notification and the record.
func (quietAlertError) SuppressSchedulerNotification() bool { return true }
