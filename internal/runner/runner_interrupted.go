package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/obs"
	"github.com/chetto1983/aura/internal/redact"
)

// interruptedRoundFormat is what a person reads where the answer should have been.
//
// Bracketed and machine-recognisable, in the shape readToolOutputPointer already uses for
// text this system generated, rather than prose pretending to be the assistant. It names the
// reason from a fixed vocabulary (interruptionReason) and never the upstream error text: a
// conversation turn is exported, shared and shown, and an upstream error string is the wrong
// thing to put somewhere that durable. The raw error goes to the log, where an operator can
// read it and a reader of the conversation cannot.
const interruptedRoundFormat = "[run interrupted before it produced an answer: %s; " +
	"the question above is unanswered — send it again to retry]"

// BeginShutdown marks that the daemon is stopping, before it cancels any turn.
func (r *Runner) BeginShutdown() { r.stopping.Store(true) }

// ShuttingDown reports whether BeginShutdown ran.
func (r *Runner) ShuttingDown() bool { return r.stopping.Load() }

// interruptionReason maps the bounded error class to a phrase a person can act on.
func interruptionReason(cause error) string {
	switch obs.ErrorClass(cause) {
	case "canceled":
		return tools.RunStopped
	case "timeout":
		return "the model did not answer in time"
	case "unavailable":
		return "the model provider was unavailable or overloaded"
	case "permission":
		return "the model provider refused the request"
	case "invalid":
		return "the model provider rejected the request"
	default:
		return "an internal error stopped it"
	}
}

// recordInterruptedRound writes the turn that a killed round never got to write.
//
// A round persists the person's message when it starts and the assistant's when it ends, so
// anything that stops the process in between leaves a question with nothing after it.
// REPRODUCED on the live stack 2026-08-16 by restarting the daemon mid-run: a user turn, no
// assistant turn, no cache_metrics row — byte for byte the fingerprint of the 2026-08-13
// event where the operator waited three minutes and asked the same thing again. Nothing
// recorded the loss, so silence was indistinguishable from a slow answer, and asking again
// was the only move available.
//
// The write uses context.WithoutCancel for the same reason flushPause does, and here the
// reason is sharper: this runs BECAUSE the context died, so inheriting its cancellation
// would drop the only record that the failure ever happened.
func (r *Runner) recordInterruptedRound(ctx context.Context, tr *turnTracker, roundErr error) error {
	if tr == nil || tr.answered || tr.paused {
		return nil
	}
	// A pause and an answer are the two ways a round ends well. Anything else needs a
	// cause to report; without one this stays out of the way rather than inventing a
	// failure for a conversation that never had one.
	if roundErr == nil && ctx.Err() == nil {
		return nil
	}
	// A prelude stopped after its Starts leaves its records running; the next turn's recovery
	// answers them right after the parked turn, where this turn would sit between them (D24).
	if _, open, err := r.openParkedTurn(context.WithoutCancel(ctx), tr.convID); err != nil || open {
		return err
	}
	cause := roundErr
	if cause == nil {
		cause = ctx.Err()
	}
	// A stop the caller asked for is still recorded, but it is not a failure to warn about. A
	// daemon shutting down cancels the same way, and does lose the answer.
	log := slog.Warn
	if errors.Is(cause, context.Canceled) && errors.Is(ctx.Err(), context.Canceled) && !r.ShuttingDown() {
		log = slog.Info
	}
	log("runner: round ended with no answer; recording it in the conversation",
		"conv", redact.Line(tr.convID), "cause", redact.Line(cause.Error()))
	return r.Conv.AppendTurn(context.WithoutCancel(ctx), conversations.AppendTurnParams{
		ConversationID: tr.convID,
		Role:           llm.RoleAssistant,
		Content:        fmt.Sprintf(interruptedRoundFormat, interruptionReason(cause)),
	})
}
