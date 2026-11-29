package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/redact"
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

// parkedTurnState is the open parked turn of a conversation (D24): its calls and records, how many
// of its other cards (drafts, host review) are still pending, and when its last card was decided.
type parkedTurnState struct {
	AssistantSeq  int
	Calls         []string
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
// the conversation's owner is scoped to it first, as a turn is. The run's path ends at the
// context's branch leaf.
func (r *Runner) openParkedTurn(ctx context.Context, convID string) (parkedTurnState, bool, error) {
	return r.openParkedTurnOn(ctx, convID, branchLeaf(ctx))
}

// openParkedTurnOn is openParkedTurn on the path ending at leaf (<= 0: the turn written last). A
// turn passes the leaf it loads its own path from, which for a branch re-run is the fork's leaf
// and not the context's.
func (r *Runner) openParkedTurnOn(ctx context.Context, convID string, leaf int) (parkedTurnState, bool, error) {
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
	seq, anchor, after, err := r.parkedTurnOnPath(ctx, convID, leaf, open)
	if err != nil {
		return parkedTurnState{}, true, err
	}
	state := parkedTurnState{AssistantSeq: seq, Calls: anchor.Calls}
	if state.Records, err = r.toolApprovals.Decided(ctx, owner, convID, state.AssistantSeq); err != nil {
		return parkedTurnState{}, true, fmt.Errorf("read the parked turn's records: %w", err)
	}
	pending, err := r.pause.ListPending(ctx, convID)
	if err != nil {
		return parkedTurnState{}, true, fmt.Errorf("read the parked turn's cards: %w", err)
	}
	for _, p := range pending {
		if slices.Contains(state.Calls, p.ToolCallID) {
			state.PendingCards++
		}
	}
	state.LastDecidedAt = lastDecision(state.Records, anchor, after)
	return state, true, nil
}

// parkedTurnOnPath is the open records' parked turn on the run's path (the one ending at leaf),
// read with its place on that path. Records of a turn off the path stay open only until the next
// close, so the first such turn answers when none is on it.
func (r *Runner) parkedTurnOnPath(ctx context.Context, convID string, leaf int, open []toolapprovals.Record) (int, conversations.PathTurn, []conversations.PathTurn, error) {
	var seqs []int
	for _, rec := range open {
		if !slices.Contains(seqs, rec.AssistantSeq) {
			seqs = append(seqs, rec.AssistantSeq)
		}
	}
	var first conversations.PathTurn
	var firstAfter []conversations.PathTurn
	for i, seq := range seqs {
		anchor, after, onPath, err := r.paths.PathAfter(ctx, convID, leaf, seq)
		if err != nil {
			return 0, conversations.PathTurn{}, nil, fmt.Errorf("read the parked turn: %w", err)
		}
		if onPath {
			return seq, anchor, after, nil
		}
		if i == 0 {
			first, firstAfter = anchor, after
		}
	}
	return seqs[0], first, firstAfter, nil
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

// holdBehindParkedTurn holds the conversation's queued steers while they must wait
// (steersMustWait) and reports whether it did: the caller then delivers nothing. The caller holds
// the conversation's lock.
func (r *Runner) holdBehindParkedTurn(ctx context.Context, convID string) (bool, error) {
	if err := r.answerExpiredDrafts(ctx, convID); err != nil {
		return false, err
	}
	wait, err := r.steersMustWait(ctx, convID)
	if err != nil || !wait {
		return wait, err
	}
	return true, r.holdSteers(ctx, convID)
}

// steersMustWait reports an open parked turn, or a message draft waiting for its review. A
// draft's pause has no record (D10), and a turn run before its review answers its call with the
// crash stand-in, so the send's own result then lands as an orphan (measured 2026-11-29).
func (r *Runner) steersMustWait(ctx context.Context, convID string) (bool, error) {
	if _, open, err := r.openParkedTurn(ctx, convID); err != nil || open || r.pause == nil {
		return open, err
	}
	pending, err := r.pause.ListPending(ctx, convID)
	if err != nil {
		return false, fmt.Errorf("read the conversation's cards: %w", err)
	}
	for _, p := range pending {
		if !isDraftReview(p) {
			continue
		}
		if held, err := r.draftHolds(ctx, p); err != nil || held {
			return held, err
		}
	}
	return false, nil
}

func isDraftReview(p askuser.Pending) bool { return messagedrafts.IsReviewPause(p.ResumeContext) }

// draftHolds reports a review pause whose draft is still there: a missing draft sends nothing.
// Without a readable draft id or the draft store, the pause alone counts.
func (r *Runner) draftHolds(ctx context.Context, p askuser.Pending) (bool, error) {
	id, ok := messagedrafts.PauseDraftID(p.ResumeContext)
	if !ok || r.messageDrafts == nil {
		return true, nil
	}
	_, err := r.messageDrafts.Get(ctx, identityctx.IdentityID(ctx), id)
	if errors.Is(err, messagedrafts.ErrUnavailable) {
		return false, nil
	}
	if err != nil {
		return true, fmt.Errorf("read the card's draft: %w", err)
	}
	return true, nil
}

// answerExpiredDrafts answers the review of each draft that expired unanswered: it can send
// nothing, while its pause would hold the conversation until the 48 h sweep. The model then reads
// that nothing was sent. While a parked turn is open, only its own drafts are answered: an older
// draft's answer would land after the parked turn, which would then never be ready.
func (r *Runner) answerExpiredDrafts(ctx context.Context, convID string) error {
	if r.messageDrafts == nil || r.pause == nil {
		return nil
	}
	parked, open, err := r.openParkedTurn(ctx, convID)
	if err != nil {
		return err
	}
	pending, err := r.pause.ListPending(ctx, convID)
	if err != nil {
		return fmt.Errorf("read the conversation's cards: %w", err)
	}
	for _, p := range pending {
		id, ok := messagedrafts.PauseDraftID(p.ResumeContext)
		if !ok || open && !slices.Contains(parked.Calls, p.ToolCallID) {
			continue
		}
		draft, err := r.messageDrafts.Reconcile(ctx, identityctx.IdentityID(ctx), id)
		if errors.Is(err, messagedrafts.ErrUnavailable) || err == nil && draft.Status != messagedrafts.StatusExpired {
			continue
		}
		if err == nil {
			// An expired review answers either verb the same way and sends nothing.
			_, err = r.ResolveMessageDraft(ctx, id, "decline", nil)
		}
		if err != nil {
			return fmt.Errorf("answer the expired draft %s: %w", id, err)
		}
	}
	return nil
}

// holdSteers stops the expiry of the conversation's queued steers behind its parked turn.
func (r *Runner) holdSteers(ctx context.Context, convID string) error {
	if r.steerHold == nil {
		return nil
	}
	if err := r.steerHold.Hold(ctx, convID); err != nil {
		return fmt.Errorf("hold the steers behind the parked turn: %w", err)
	}
	return nil
}

// releaseIfClosed gives the held steers their clock back once nothing keeps them waiting
// (steersMustWait). Every method that settles a record or a draft calls it after its commit. A
// failure is only logged: it leaves the steers held, which the next run still drains, never lost,
// and the commit before it must not read as failed.
func (r *Runner) releaseIfClosed(ctx context.Context, convID string) {
	if r.steerHold == nil {
		return
	}
	wait, err := r.steersMustWait(ctx, convID)
	if err == nil && !wait {
		err = r.steerHold.Release(ctx, convID)
	}
	if err != nil {
		slog.Warn("runner: the steers behind a closed parked turn stay held",
			"conv", redact.Line(convID), "err", redact.Line(err.Error()))
	}
}
