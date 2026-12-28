package runner

import (
	"context"
	"fmt"
	"iter"
	"time"

	"github.com/chetto1983/aura/internal/agent"
)

// SteerPusher is the producer half of the shared steer store. It stays separate
// from agent.SteerInbox's Drain-only contract: ordinary agents can consume but
// only composition-owned runtime dispatchers can manufacture a wake.
type SteerPusher interface {
	Push(conv, source, text string) error
}

// LateNotice is a SteerPusher whose text is settled only once the conversation is idle: what the
// turn ahead of the wake already read is left out, and false means there is nothing to say.
type LateNotice interface {
	SteerPusher
	Notice() (string, bool)
}

// WakeText is what a wake pushes through pusher. It is asked under the conversation's lock.
func WakeText(pusher SteerPusher, text string) (string, bool) {
	if late, ok := pusher.(LateNotice); ok {
		return late.Notice()
	}
	return text, true
}

// WakeWithSteer serialises an internally-generated steer with the conversation's
// ordinary Runner turns. The lock is acquired before Push: an ending foreground
// turn therefore cannot drain this row and leave a separately scheduled empty
// wake behind. Once pushed, the ordinary LlmAgent start-of-round drain owns the
// message, persistence and attribution envelope.
func (r *Runner) WakeWithSteer(
	ctx context.Context,
	convID string,
	pusher SteerPusher,
	source string,
	text string,
) iter.Seq2[*agent.Event, error] {
	return func(yield func(*agent.Event, error) bool) {
		if pusher == nil {
			yield(nil, fmt.Errorf("wake with steer: pusher is not configured"))
			return
		}
		scopedCtx, err := r.scopeContextToConversation(ctx, convID)
		if err != nil {
			yield(nil, err)
			return
		}
		lockedCtx := scopedCtx
		if !threadLockHeld(scopedCtx) {
			unlock, err := r.LockThread(scopedCtx, convID)
			if err != nil {
				yield(nil, err)
				return
			}
			defer unlock()
			lockedCtx = WithThreadLockHeld(scopedCtx)
		}
		if err := lockedCtx.Err(); err != nil {
			yield(nil, err)
			return
		}
		notice, due := WakeText(pusher, text)
		if !due {
			return
		}
		// A wake settles what it can of an open parked turn, then leaves the steer held behind it:
		// a background wake never runs an accepted call (D4.5).
		if _, _, err := r.settleParkedTurn(lockedCtx, convID, 0, time.Now()); err != nil {
			yield(nil, fmt.Errorf("wake with steer: %w", err))
			return
		}
		if err := pusher.Push(convID, source, notice); err != nil {
			yield(nil, fmt.Errorf("wake with steer: push: %w", err))
			return
		}
		if held, err := r.holdBehindParkedTurn(lockedCtx, convID); err != nil || held {
			if err != nil {
				yield(nil, fmt.Errorf("wake with steer: %w", err))
			}
			return
		}
		inner := r.turnLocked(lockedCtx, convID, turnInput{})
		for ev, runErr := range r.deliverLeftoverSteer(lockedCtx, convID, inner) {
			if !yield(ev, runErr) {
				return
			}
		}
	}
}

// LockThread waits for the conversation's run lock until ctx ends: the wake's
// counterpart to TryLockThread, which an operator's run uses to answer 409 instead.
// A wake queues behind the turn in progress, or the deletion, and still drains cleanly on daemon
// shutdown while a foreground turn owns the lock. A host that registers the wake as
// a run (agui) takes the lock here and hands WakeWithSteer the ctx that says so.
func (r *Runner) LockThread(ctx context.Context, convID string) (func(), error) {
	mu, key := r.lockForThread(ctx, convID), newSessionKey(ctx, convID)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, going := r.deleting.Load(key); !going && mu.TryLock() {
			return mu.Unlock, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}
