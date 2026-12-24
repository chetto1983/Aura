package runner

import (
	"context"
	"errors"
	"fmt"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// StopApproved closes as cancelled the approved calls of the conversation that have not begun: the
// person's Stop. A call that has begun ends by itself, and a card nobody answered stays open, which
// is what a cancel of the whole turn (cancelParkedTurn) does not leave. The caller holds the thread
// lock.
//
// Each call closes with its answer in one commit, so an error leaves the calls after it approved,
// and the same Stop can be asked again.
func (r *Runner) StopApproved(ctx context.Context, convID string) error {
	if !threadLockHeld(ctx) {
		return errors.New("stop approved calls: conversation lock is required")
	}
	if r.toolApprovals == nil {
		return nil
	}
	ctx, err := r.scopeContextToConversation(ctx, convID)
	if err != nil {
		return fmt.Errorf("stop approved calls: %w", err)
	}
	open, err := r.toolApprovals.Open(ctx, identityctx.IdentityID(ctx), convID)
	if err != nil {
		return fmt.Errorf("stop approved calls: %w", err)
	}
	approved := parkedTurnState{Records: open}.accepted()
	if err := r.closeParkedTurn(ctx, convID, approved, toolapprovals.StatusCancelled); err != nil {
		return fmt.Errorf("stop approved calls: %w", err)
	}
	r.releaseIfClosed(ctx, convID)
	return nil
}
