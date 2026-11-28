package runner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// acceptedRunWindow is how long an accepted call waits for its continuation, counted from the
// last decision of its parked turn (D21): the drafts' review window.
const acceptedRunWindow = 30 * time.Minute

// ErrParkedTurnOpen refuses a write that would land after a parked turn whose cards are not all
// settled: MintApprovalPause's caller retries on its next cadence.
var ErrParkedTurnOpen = errors.New("conversation has an open parked turn")

// SteerHolder stops and restarts the expiry of a conversation's queued steers (D24). A steer
// queued behind an open parked turn waits for it without lapsing; its clock starts at the close.
type SteerHolder interface {
	Hold(ctx context.Context, convID string) error
	Release(ctx context.Context, convID string) error
}

// PathReader reads a parked turn's place on a path. *conversations.Store satisfies it.
type PathReader interface {
	PathAfter(ctx context.Context, conversationID string, leafSeq, anchorSeq int) (anchor conversations.PathTurn, after []conversations.PathTurn, onPath bool, err error)
}

// parkedTurnState is the open parked turn of a conversation (D24): its records, how many of its
// other cards (drafts, host review) are still pending, and when its last card was decided.
type parkedTurnState struct {
	AssistantSeq  int
	Records       []toolapprovals.Record
	PendingCards  int
	LastDecidedAt time.Time
}

// Ready reports that every card of the turn is decided and nothing of it is still running, so its
// accepted calls may run.
func (s parkedTurnState) Ready() bool {
	return s.PendingCards == 0 && !slices.ContainsFunc(s.Records, func(rec toolapprovals.Record) bool {
		return rec.Status == toolapprovals.StatusPending || rec.Status == toolapprovals.StatusRunning
	})
}

// accepted are the turn's accepted records, in the model's order.
func (s parkedTurnState) accepted() []toolapprovals.Record {
	return slices.DeleteFunc(slices.Clone(s.Records), func(rec toolapprovals.Record) bool {
		return rec.Status != toolapprovals.StatusAccepted
	})
}

// openParkedTurn is the one predicate every site that would write after a parked turn reads: it
// holds while any record of the conversation is pending, accepted or running. A context without
// the conversation's owner is scoped to it first, as a turn is.
func (r *Runner) openParkedTurn(ctx context.Context, convID string) (parkedTurnState, bool, error) {
	if r.toolApprovals == nil {
		return parkedTurnState{}, false, nil
	}
	ctx, err := r.scopeContextToConversation(ctx, convID)
	if err != nil {
		return parkedTurnState{}, false, err
	}
	owner := identityctx.IdentityID(ctx)
	open, err := r.toolApprovals.Open(ctx, owner, convID)
	if err != nil || len(open) == 0 {
		return parkedTurnState{}, false, err
	}
	if r.paths == nil {
		return parkedTurnState{}, true, errors.New("runner: an open parked turn needs Deps.Paths")
	}
	state := parkedTurnState{AssistantSeq: open[0].AssistantSeq}
	if state.Records, err = r.toolApprovals.Decided(ctx, owner, convID, state.AssistantSeq); err != nil {
		return parkedTurnState{}, true, fmt.Errorf("read the parked turn's records: %w", err)
	}
	anchor, after, _, err := r.paths.PathAfter(ctx, convID, 0, state.AssistantSeq)
	if err != nil {
		return parkedTurnState{}, true, fmt.Errorf("read the parked turn: %w", err)
	}
	pending, err := r.pause.ListPending(ctx, convID)
	if err != nil {
		return parkedTurnState{}, true, fmt.Errorf("read the parked turn's cards: %w", err)
	}
	for _, p := range pending {
		if slices.Contains(anchor.Calls, p.ToolCallID) {
			state.PendingCards++
		}
	}
	state.LastDecidedAt = lastDecision(state.Records, anchor, after)
	return state, true, nil
}

// lastDecision is when the turn's last card was decided (D21): the latest record decision, or the
// latest answer a call of the turn got, which is how a draft or host-review card without a record
// shows its decision. The siblings' results are older than any decision, so they never move it.
func lastDecision(records []toolapprovals.Record, anchor conversations.PathTurn, after []conversations.PathTurn) time.Time {
	var last time.Time
	for _, rec := range records {
		if rec.DecidedAt.After(last) {
			last = rec.DecidedAt
		}
	}
	for _, t := range after {
		if t.Role == llm.RoleTool && slices.Contains(anchor.Calls, t.ToolCallID) && t.CreatedAt.After(last) {
			last = t.CreatedAt
		}
	}
	return last
}

// holdBehindParkedTurn holds the conversation's queued steers while its parked turn is open and
// reports whether it did: the caller then delivers nothing.
func (r *Runner) holdBehindParkedTurn(ctx context.Context, convID string) (bool, error) {
	_, open, err := r.openParkedTurn(ctx, convID)
	if err != nil || !open {
		return open, err
	}
	if r.steerHold != nil {
		if err := r.steerHold.Hold(ctx, convID); err != nil {
			return true, fmt.Errorf("hold the steers behind the parked turn: %w", err)
		}
	}
	return true, nil
}

// releaseIfClosed gives the held steers their clock back once no record of the conversation is
// open. Every method that settles a record calls it after its commit.
func (r *Runner) releaseIfClosed(ctx context.Context, convID string) error {
	if r.steerHold == nil {
		return nil
	}
	if _, open, err := r.openParkedTurn(ctx, convID); err != nil || open {
		return err
	}
	if err := r.steerHold.Release(ctx, convID); err != nil {
		return fmt.Errorf("release the steers behind the parked turn: %w", err)
	}
	return nil
}
