package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/toolinvocations"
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

// callResult is what the call's record says of its end.
func callResult(ti *agent.ToolInvocation) toolapprovals.CallResult {
	switch {
	case ti.Status == toolinvocations.StatusCanceled:
		return toolapprovals.CallUnknown
	case ti.Error != "":
		return toolapprovals.CallFailed
	default:
		return toolapprovals.CallSucceeded
	}
}

// settleApprovedCall stores an approved call's tool turn and ends its record in one commit: done
// when it ran, failed too when its tool returned an error, unknown when it may have acted without
// its answer; not_run when it was refused (a
// hook, D22, or the gateway), held because the run stopped, or never started. Another process that
// shares the database can settle the record while the call runs here; its answer then stands and
// this one is not stored.
func (r *Runner) settleApprovedCall(ctx context.Context, call persistedCall, turn conversations.AppendTurnParams, notRun bool, result toolapprovals.CallResult) error {
	from, to := toolapprovals.StatusRunning, result.Status()
	if !call.started {
		from = toolapprovals.StatusAccepted
	}
	if notRun || !call.started {
		to, result = toolapprovals.StatusNotRun, toolapprovals.CallSucceeded
	}
	err := r.resumeCommitter.CommitParkedOutcome(ctx, call.recordID, from, to, result, turn)
	if errors.Is(err, toolapprovals.ErrUnavailable) {
		slog.Warn("approved call's record had already left its state when the call ended: its result was not stored",
			"conv", redact.Line(turn.ConversationID), "call", redact.Line(turn.ToolCallID), "expected", string(from))
		return nil
	}
	if err != nil {
		return fmt.Errorf("settle approved call %s as %s: %w", turn.ToolCallID, to, err)
	}
	return nil
}

// releaseAfterPrelude releases the steers held behind the parked turn once the last approved call
// of the batch is settled.
func (r *Runner) releaseAfterPrelude(ctx context.Context, tr *turnTracker) {
	for _, c := range tr.persistedCalls {
		if c.recordID != "" {
			return
		}
	}
	r.releaseIfClosed(ctx, tr.convID)
}
