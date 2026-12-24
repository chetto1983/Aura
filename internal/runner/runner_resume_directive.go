package runner

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/redact"
)

// ResolveOutcome is the runner-owned decision about what a channel does after a pause
// resolves. It is a semantic CODE (never user prose): the runner is not locale-aware, so
// each channel maps Approved/Rejected to its own localized confirmation.
type ResolveOutcome int

// The ResolveOutcome codes a channel switches on to render a resolved pause.
const (
	OutcomeContinue   ResolveOutcome = iota // in-session: the channel drives its own continuation render
	OutcomeApproved                         // worker gate approved: render its deterministic confirmation
	OutcomeRejected                         // worker gate rejected: render its deterministic confirmation
	OutcomePending                          // remaining>0: another card holds the turn; render the next pause
	OutcomeTerminated                       // cancel: the runner already auto-resolved; nothing to render
)

// ResolveDirective is the single output of resolving one pause. Both Telegram and the
// cockpit render it; neither re-derives the continue-vs-outcome decision (codex/ADK
// "one resolver, transports only render it").
type ResolveDirective struct {
	Outcome   ResolveOutcome
	Remaining int
}

// directiveAfter is what every surface does after an answer that is already committed. An answer to
// a worker continues the worker alone, so it counts every card, for the surface that shows the next
// one. The conversation's own answer counts the cards its next turn waits for (ownCardsLeft).
func (r *Runner) directiveAfter(ctx context.Context, answered askuser.Pending, action string) (ResolveDirective, error) {
	count := r.ownCardsLeft
	if answered.OwningWorkerID != "" {
		count = r.remainingPending
	}
	remaining, err := count(ctx, answered.ConversationID)
	if err != nil {
		return ResolveDirective{}, err
	}
	return classifyResolve(answered, action, remaining), nil
}

// ownCardsLeft counts the cards the conversation's next turn waits for, by that turn's own rule
// (prepareParkedTurn): the parked turn's while one is open, else every one no worker owns. A draft
// whose review is over is answered first: no surface lists it any more, so nobody else would.
func (r *Runner) ownCardsLeft(ctx context.Context, convID string) (int, error) {
	waiting, err := r.ownCards(ctx, convID)
	if err != nil {
		return 0, err
	}
	if slices.ContainsFunc(waiting, isDraftReview) {
		r.answerDraftsBeforeCounting(ctx, convID)
		if waiting, err = r.ownCards(ctx, convID); err != nil {
			return 0, err
		}
	}
	if len(waiting) == 0 {
		return 0, nil
	}
	parked, open, err := r.openParkedTurn(ctx, convID)
	if err != nil {
		slog.Warn("runner: the parked turn of an answered conversation was not read; every card counts",
			"conv", redact.Line(convID), "err", redact.Line(err.Error()))
		return len(waiting), nil
	}
	if open {
		return parked.PendingCards, nil
	}
	return len(waiting), nil
}

// ownCards are the conversation's pending pauses that no worker owns.
func (r *Runner) ownCards(ctx context.Context, convID string) ([]askuser.Pending, error) {
	pending, err := r.pause.ListPending(ctx, convID)
	if err != nil {
		return nil, fmt.Errorf("read the conversation's cards: %w", err)
	}
	return slices.DeleteFunc(pending, func(p askuser.Pending) bool { return p.OwningWorkerID != "" }), nil
}

// answerDraftsBeforeCounting answers the drafts whose outcome is settled. The decision before it is
// committed, so a failure is only logged, and the draft counts as waiting. A question is answered
// without the thread lock: a run that holds it then keeps the drafts.
func (r *Runner) answerDraftsBeforeCounting(ctx context.Context, convID string) {
	ctx, unlock, err := r.lockUnlessHeld(ctx, convID)
	if err != nil {
		return
	}
	defer unlock()
	if _, err := r.answerSettledDrafts(ctx, convID); err != nil {
		slog.Warn("runner: a settled draft of an answered conversation still counts as waiting",
			"conv", redact.Line(convID), "err", redact.Line(err.Error()))
	}
}

// classifyResolve is the ONE continuation/outcome decision. Pure function of the pause's
// nature + the action + the remaining count — no channel/transport input.
//
//	cancel                              -> Terminated (runner already aborted the turn)
//	remaining>0                         -> Pending (more FIFO pauses to answer first)
//	worker-owned approval              -> Approved/Rejected (the worker owns continuation)
//	otherwise                          -> Continue (including a pre-upgrade creation card's closing answer)
func classifyResolve(pending askuser.Pending, action string, remaining int) ResolveDirective {
	if action == askuser.ActionCancel {
		return ResolveDirective{Outcome: OutcomeTerminated}
	}
	if remaining > 0 {
		return ResolveDirective{Outcome: OutcomePending, Remaining: remaining}
	}
	if pending.OwningWorkerID != "" {
		if action == askuser.ActionDecline {
			return ResolveDirective{Outcome: OutcomeRejected}
		}
		return ResolveDirective{Outcome: OutcomeApproved}
	}
	return ResolveDirective{Outcome: OutcomeContinue}
}
