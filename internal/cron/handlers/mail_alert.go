package handlers

import (
	"context"
	"errors"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
)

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
	return HandlerMeta{Kind: KindMailAlert, MaxDuration: mailSweepMaxDuration}
}

// Run tells the alert, and returns the tick's counts to the run's ledger.
func (h MailAlertHandler) Run(ctx context.Context, job Job) (string, error) {
	if h.Watch == nil {
		return "", quietSweepError{errMailAlertUnconfigured}
	}
	out, err := h.Watch.Tick(ctx, identityctx.IdentityID(ctx))
	offerAnswers(job, out)
	return endSweep(job, out.Notice, out.Summary, err)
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
