package runner

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/llm"
)

// ContinuationDue reports whether the conversation still waits for the turn that goes on from an
// answered pause. The caller holds the thread lock, and when it is due drives Turn with no message
// under the same hold. A turn with no message calls the model whatever it finds, so a host that
// was not the first to come asks here: once another run went on, or a message closed the parked
// turn, nothing is due.
//
// An accepted call shows by its open record. With none left (only declines, or a question's
// answer) the conversation ends in that answer, a tool turn nobody replied to. A record written
// after it by a scheduled run reads as the reply, because the two are stored alike.
func (r *Runner) ContinuationDue(ctx context.Context, convID string) (bool, error) {
	if !threadLockHeld(ctx) {
		return false, errors.New("continuation: conversation lock is required")
	}
	ctx, err := r.scopeContextToConversation(ctx, convID)
	if err != nil {
		return false, err
	}
	ctx, parked, err := r.prepareParkedTurn(ctx, convID, turnInput{})
	if err != nil || parked.outcome != 0 {
		return err == nil && parked.outcome == parkedTurnReady, err
	}
	pending, err := r.pause.ListPending(ctx, convID)
	if err != nil {
		return false, fmt.Errorf("continuation: read the conversation's cards: %w", err)
	}
	if slices.ContainsFunc(pending, func(p askuser.Pending) bool { return p.OwningWorkerID == "" }) {
		return false, nil
	}
	head, err := r.Conv.LatestTurnSeq(ctx, convID)
	if err != nil || head <= 0 || r.paths == nil {
		return false, err
	}
	last, _, _, err := r.paths.PathAfter(ctx, convID, head, head)
	if err != nil {
		return false, fmt.Errorf("continuation: read the last turn: %w", err)
	}
	return last.Role == llm.RoleTool, nil
}
