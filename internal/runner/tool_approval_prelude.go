package runner

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// persistedCall is a call an assistant turn already persisted carries (D5): a park round's
// sibling, or an accepted call the continuation's prelude runs, which names its record. started
// records that its Start was seen; an End without one is a synthetic result whose ledger end would
// close no start.
type persistedCall struct {
	recordID string
	started  bool
}

// startApprovedCall moves an accepted call's record to running at its Start, before anything of
// the prelude's batch executes. A record that is no longer accepted (cancelled, or closed behind
// the run's back) fails the move, and the error stops the dispatch before it runs anything; the
// calls already started are recovered as unknown by the next turn (D4.1).
func (r *Runner) startApprovedCall(ctx context.Context, call persistedCall, toolCallID string) error {
	if call.recordID == "" {
		return nil
	}
	if err := r.toolApprovals.Transition(ctx, identityctx.IdentityID(ctx), call.recordID,
		toolapprovals.StatusAccepted, toolapprovals.StatusRunning); err != nil {
		return fmt.Errorf("start approved call %s: %w", toolCallID, err)
	}
	return nil
}

// settleApprovedCall ends an approved call's record once its tool turn is stored: done when it ran,
// not_run when it was refused (a hook, D22, or the gateway) or never started. The last one releases
// the steers held behind the parked turn; a failed release leaves them held, never lost.
func (r *Runner) settleApprovedCall(ctx context.Context, tr *turnTracker, call persistedCall, toolCallID string, refused bool) error {
	from, to := toolapprovals.StatusRunning, toolapprovals.StatusDone
	if !call.started {
		from = toolapprovals.StatusAccepted
	}
	if refused || !call.started {
		to = toolapprovals.StatusNotRun
	}
	if err := r.toolApprovals.Transition(ctx, identityctx.IdentityID(ctx), call.recordID, from, to); err != nil {
		return fmt.Errorf("settle approved call %s as %s: %w", toolCallID, to, err)
	}
	for _, c := range tr.persistedCalls {
		if c.recordID != "" {
			return nil
		}
	}
	if err := r.releaseIfClosed(ctx, tr.convID); err != nil {
		slog.Warn("runner: the steers behind a closed parked turn stay held",
			"conv", redact.Line(tr.convID), "err", redact.Line(err.Error()))
	}
	return nil
}
