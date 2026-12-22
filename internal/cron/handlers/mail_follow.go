package handlers

import (
	"context"
	"errors"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailfollow"
)

var errMailFollowUnconfigured = errors.New("the mail follow-ups have no database to read")

// MailFollows runs one identity's sweep. The live *mailfollow.Watch satisfies it.
type MailFollows interface {
	Tick(ctx context.Context, identityID string) (mailfollow.Outcome, error)
}

// MailFollowHandler sweeps the mail conversations a person follows
// (docs/superpowers/specs/2026-12-21-mail-follow-ups-design.md).
type MailFollowHandler struct {
	Watch MailFollows
}

// Meta declares the kind. A missed sweep is not caught up: the next one reads from the same lines.
func (MailFollowHandler) Meta() HandlerMeta {
	return HandlerMeta{Kind: KindMailFollow, MaxDuration: mailSweepMaxDuration}
}

// Run tells who wrote and which deadlines passed, and returns the sweep's counts to the run's
// ledger.
func (h MailFollowHandler) Run(ctx context.Context, job Job) (string, error) {
	if h.Watch == nil {
		return "", quietSweepError{errMailFollowUnconfigured}
	}
	out, err := h.Watch.Tick(ctx, identityctx.IdentityID(ctx))
	return endSweep(job, offerChoices(job, out), out.Summary, err)
}

// offerChoices sets the notice's buttons, or, where the notice shows none, writes the choices under
// it for the person to type.
func offerChoices(job Job, out mailfollow.Outcome) string {
	if job.Offer == nil {
		if out.Typed == "" {
			return out.Notice
		}
		return out.Notice + "\n\n" + out.Typed
	}
	if len(out.Buttons) > 0 {
		buttons := make([]Button, len(out.Buttons))
		for i, b := range out.Buttons {
			buttons[i] = Button(b)
		}
		job.Offer(buttons)
	}
	return out.Notice
}
