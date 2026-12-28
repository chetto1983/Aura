package runner

import (
	"context"
	"errors"
	"fmt"
)

// ErrCardWaiting refuses what would leave a card of the conversation with nothing behind it.
var ErrCardWaiting = errors.New("a request of this conversation waits for an answer")

// ClearConversation makes the next turn of the conversation start afresh (conversations.Store.Clear) and
// returns the turn it does so after. What was approved "for this conversation" ends with it. A card that
// waits refuses it: the answer would be read without the call it answers. The caller holds the thread lock.
func (r *Runner) ClearConversation(ctx context.Context, convID string) (int, error) {
	if !threadLockHeld(ctx) {
		return 0, errors.New("clear: conversation lock is required")
	}
	ctx, err := r.scopeContextToConversation(ctx, convID)
	if err != nil {
		return 0, fmt.Errorf("clear: %w", err)
	}
	if _, err := r.answerSettledDrafts(ctx, convID); err != nil {
		return 0, fmt.Errorf("clear: %w", err)
	}
	pending, err := r.pause.ListPending(ctx, convID)
	if err != nil {
		return 0, fmt.Errorf("clear: read the conversation's cards: %w", err)
	}
	if len(pending) > 0 {
		return 0, ErrCardWaiting
	}
	// Every card is answered and the approved call has still to run, or runs.
	if _, open, err := r.openParkedTurn(ctx, convID); err != nil {
		return 0, fmt.Errorf("clear: %w", err)
	} else if open {
		return 0, ErrThreadBusy
	}
	seq, err := r.Conv.Clear(ctx, convID)
	if err != nil {
		return 0, err
	}
	r.gateway.ForgetSessionGrants(convID)
	return seq, nil
}
