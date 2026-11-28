package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// closeParkedTurn ends every record of a parked turn that has not run in to, cancelled or
// not_run, and answers its call with that state's text. A pending record closes with its pause,
// through a resume claim, so the D1 trigger sees the record decided first. An accepted record's
// pause is already resumed, so it moves through CommitParkedOutcome. A running record is left to
// the next turn's recovery, which knows whether its result landed, and so is an accepted record
// whose Start won the race to running: its own result answers it.
//
// The pending claim is built from the record, not read back through the pause store, whose lazy
// expiry would hide a pause past its TTL that the sweep has not reached yet.
func (r *Runner) closeParkedTurn(ctx context.Context, convID string, records []toolapprovals.Record, to toolapprovals.Status) error {
	for _, rec := range records {
		text, err := settledText(to, rec.ToolName, rec.Brief)
		if err != nil {
			return err
		}
		turn := conversations.AppendTurnParams{ConversationID: convID, Role: llm.RoleTool, ToolCallID: rec.ToolCallID, Content: text}
		switch rec.Status {
		case toolapprovals.StatusPending:
			err = r.resumeCommitter.CommitResume(ctx, ResumeClaim{
				Token: rec.PauseToken, Answer: askuser.ResumeAnswer{Action: askuser.ActionExpired, Content: text},
				Turn: turn, toolApproval: &toolApprovalDecision{to: to},
			})
		case toolapprovals.StatusAccepted:
			err = r.resumeCommitter.CommitParkedOutcome(ctx, rec.ID, toolapprovals.StatusAccepted, to, turn)
			if errors.Is(err, toolapprovals.ErrUnavailable) {
				continue
			}
		}
		if err != nil {
			return fmt.Errorf("close parked call %s as %s: %w", rec.ToolCallID, to, err)
		}
	}
	return nil
}

// parkedTurnOutcome is what a turn does about its conversation's open parked turn (P12). The zero
// value is none: there is nothing to run, and the turn runs as it would without one.
type parkedTurnOutcome int

const (
	// parkedTurnReady: the turn runs the accepted calls first, then the model.
	parkedTurnReady parkedTurnOutcome = iota + 1
	// parkedTurnNotReady: a card of the parked turn is still to decide, or the turn is no longer
	// the path's tail. The turn ends with no model call and no event.
	parkedTurnNotReady
)

// parkedTurnPlan is prepareParkedTurn's decision; run holds the accepted records of a ready turn.
type parkedTurnPlan struct {
	outcome parkedTurnOutcome
	run     []toolapprovals.Record
}

// approvedCalls authorize the prelude's dispatch, one per accepted record, in the model's order.
func (p parkedTurnPlan) approvedCalls() []tools.ApprovedCall {
	out := make([]tools.ApprovedCall, len(p.run))
	for i, rec := range p.run {
		out[i] = tools.ApprovedCall{
			ConversationID: rec.ConversationID, ToolCallID: rec.ToolCallID, ToolName: rec.ToolName,
			Arguments: rec.ExecuteArgs, Fingerprint: rec.Fingerprint, OperatorID: rec.OperatorID,
			Scope: rec.Scope, Brief: rec.Brief,
		}
	}
	return out
}

// openCalls are the calls whose results the prelude is about to append (D20): the only open calls
// a loaded continuation holds.
func (p parkedTurnPlan) openCalls() map[conversations.OpenCall]struct{} {
	if len(p.run) == 0 {
		return nil
	}
	open := make(map[conversations.OpenCall]struct{}, len(p.run))
	for _, rec := range p.run {
		open[conversations.OpenCall{AssistantSeq: rec.AssistantSeq, ToolCallID: rec.ToolCallID}] = struct{}{}
	}
	return open
}

// persistedCalls are the prelude's calls as the tracker keeps them (D5): already in the parked
// assistant turn, each with its record.
func (p parkedTurnPlan) persistedCalls() map[string]persistedCall {
	if len(p.run) == 0 {
		return nil
	}
	calls := make(map[string]persistedCall, len(p.run))
	for _, rec := range p.run {
		calls[rec.ToolCallID] = persistedCall{recordID: rec.ID}
	}
	return calls
}

// prepareParkedTurn settles the conversation's open parked turn at the start of a turn, under the
// thread lock (D4), and decides what the turn does about it:
//  1. a running record becomes done when its result landed, unknown otherwise;
//  2. an accepted record past the window of its turn's last decision closes as not_run;
//  3. a turn with a message closes the open records as not_run, before its user turn lands, and a
//     branch leaf that named the head before the close then names the head after it;
//  4. a turn without one runs the accepted calls only when every card of the parked turn is decided
//     and the turn is its path's tail, followed by its own results only. A path that does not reach
//     the parked turn runs as it would without it; anything else runs nothing.
func (r *Runner) prepareParkedTurn(ctx context.Context, convID string, input turnInput) (context.Context, parkedTurnPlan, error) {
	head := input.branchLeaf
	if input.visibleUserMsg != nil {
		head = branchLeaf(ctx)
	}
	state, open, err := r.settleParkedTurn(ctx, convID, head, time.Now())
	if err != nil || !open {
		return ctx, parkedTurnPlan{}, err
	}
	if input.visibleUserMsg != nil {
		ctx, err = r.closeForMessage(ctx, convID)
		return ctx, parkedTurnPlan{}, err
	}
	anchor, after, onPath, err := r.paths.PathAfter(ctx, convID, head, state.AssistantSeq)
	if err != nil {
		return ctx, parkedTurnPlan{}, fmt.Errorf("read the parked turn's path: %w", err)
	}
	if !onPath {
		return ctx, parkedTurnPlan{}, nil
	}
	if !state.Ready() || !onlyItsOwnResults(anchor, after) {
		if r.steerHold != nil {
			if err := r.steerHold.Hold(ctx, convID); err != nil {
				return ctx, parkedTurnPlan{}, fmt.Errorf("hold the steers behind the parked turn: %w", err)
			}
		}
		return ctx, parkedTurnPlan{outcome: parkedTurnNotReady}, nil
	}
	return ctx, parkedTurnPlan{outcome: parkedTurnReady, run: state.accepted()}, nil
}

// onlyItsOwnResults reports whether everything after the parked turn answers one of its calls.
func onlyItsOwnResults(anchor conversations.PathTurn, after []conversations.PathTurn) bool {
	return !slices.ContainsFunc(after, func(t conversations.PathTurn) bool {
		return t.Role != llm.RoleTool || !slices.Contains(anchor.Calls, t.ToolCallID)
	})
}

// settleParkedTurn is steps 1 and 2 of prepareParkedTurn, which a wake also runs before it decides
// whether to deliver its steer. It returns the state left once they ran.
func (r *Runner) settleParkedTurn(ctx context.Context, convID string, head int, now time.Time) (parkedTurnState, bool, error) {
	state, open, err := r.openParkedTurn(ctx, convID)
	if err != nil || !open {
		return state, open, err
	}
	if slices.ContainsFunc(state.Records, func(rec toolapprovals.Record) bool { return rec.Status == toolapprovals.StatusRunning }) {
		if err := r.recoverRunning(ctx, convID, head, state); err != nil {
			return state, open, err
		}
		if state, open, err = r.openParkedTurn(ctx, convID); err != nil || !open {
			return state, open, err
		}
	}
	if _, err := r.closeLapsedAccepted(ctx, convID, state, now); err != nil {
		return state, open, err
	}
	return r.openParkedTurn(ctx, convID)
}

// recoverRunning is step 1 (D4.1): a call that started and has its result on the path is done; one
// without it was interrupted, and its call is answered with the unknown text. Nothing runs it again.
// The store's answer is conversation-wide, and call ids repeat across rounds, so when the run's path
// reaches the parked turn the result must be on it.
func (r *Runner) recoverRunning(ctx context.Context, convID string, head int, state parkedTurnState) error {
	owner := identityctx.IdentityID(ctx)
	_, after, onPath, err := r.paths.PathAfter(ctx, convID, head, state.AssistantSeq)
	if err != nil {
		return fmt.Errorf("read the parked turn's path: %w", err)
	}
	for _, rec := range state.Records {
		if rec.Status != toolapprovals.StatusRunning {
			continue
		}
		committed, err := r.toolApprovals.ResultCommitted(ctx, owner, rec)
		if err != nil {
			return fmt.Errorf("read the result of parked call %s: %w", rec.ToolCallID, err)
		}
		if committed && onPath {
			committed = slices.ContainsFunc(after, func(t conversations.PathTurn) bool {
				return t.Role == llm.RoleTool && t.ToolCallID == rec.ToolCallID
			})
		}
		if committed {
			err = r.toolApprovals.Transition(ctx, owner, rec.ID, toolapprovals.StatusRunning, toolapprovals.StatusDone)
		} else {
			err = r.resumeCommitter.CommitParkedOutcome(ctx, rec.ID, toolapprovals.StatusRunning, toolapprovals.StatusUnknown,
				conversations.AppendTurnParams{
					ConversationID: convID, Role: llm.RoleTool, ToolCallID: rec.ToolCallID,
					Content: unknownText(rec.ToolName, rec.Brief),
				})
		}
		if err != nil {
			return fmt.Errorf("recover parked call %s: %w", rec.ToolCallID, err)
		}
	}
	return r.releaseIfClosed(ctx, convID)
}

// closeLapsedAccepted is step 2 (D21): once every card of the turn is decided, its accepted calls
// wait at most acceptedRunWindow from the last decision, then close as not_run. A turn with a card
// still pending has no window running.
func (r *Runner) closeLapsedAccepted(ctx context.Context, convID string, state parkedTurnState, now time.Time) (int, error) {
	accepted := state.accepted()
	if !state.Ready() || len(accepted) == 0 || now.Sub(state.LastDecidedAt) <= acceptedRunWindow {
		return 0, nil
	}
	if err := r.closeParkedTurn(ctx, convID, accepted, toolapprovals.StatusNotRun); err != nil {
		return 0, err
	}
	return len(accepted), r.releaseIfClosed(ctx, convID)
}

// closeForMessage is step 3: a new message moves the conversation on, so the parked turn's calls
// that have not run close as not_run, answered before the user turn lands.
func (r *Runner) closeForMessage(ctx context.Context, convID string) (context.Context, error) {
	preHead, err := r.Conv.LatestTurnSeq(ctx, convID)
	if err != nil {
		return ctx, err
	}
	open, err := r.toolApprovals.Open(ctx, identityctx.IdentityID(ctx), convID)
	if err != nil {
		return ctx, fmt.Errorf("read the parked turn's records: %w", err)
	}
	if err := r.closeParkedTurn(ctx, convID, open, toolapprovals.StatusNotRun); err != nil {
		return ctx, err
	}
	if err := r.releaseIfClosed(ctx, convID); err != nil {
		return ctx, err
	}
	if branchLeaf(ctx) != preHead {
		return ctx, nil
	}
	head, err := r.Conv.LatestTurnSeq(ctx, convID)
	if err != nil {
		return ctx, err
	}
	return WithBranchLeaf(ctx, head), nil
}

// closeStaleAccepted is the sweep's half of D21: an accepted call whose turn is fully decided and
// whose window lapsed, with no turn coming to close it, is closed as not_run. StaleAccepted's
// candidates are read by decision time; the turn's own state decides.
func (r *Runner) closeStaleAccepted(ctx context.Context, now time.Time) (int, error) {
	if r.toolApprovals == nil || r.identity == nil {
		return 0, nil
	}
	identities, err := r.identity.ListIdentities(ctx)
	if err != nil {
		return 0, fmt.Errorf("close stale accepted calls: %w", err)
	}
	closed := 0
	for _, id := range identities {
		owned := identityctx.WithIdentityID(ctx, id.ID)
		stale, err := r.toolApprovals.StaleAccepted(owned, id.ID, now.Add(-acceptedRunWindow))
		if err != nil {
			return closed, fmt.Errorf("close stale accepted calls: %w", err)
		}
		var convs []string
		for _, rec := range stale {
			if !slices.Contains(convs, rec.ConversationID) {
				convs = append(convs, rec.ConversationID)
			}
		}
		for _, convID := range convs {
			state, open, err := r.openParkedTurn(owned, convID)
			if err == nil && open {
				var n int
				n, err = r.closeLapsedAccepted(owned, convID, state, now)
				closed += n
			}
			if err != nil {
				slog.Warn("close stale accepted calls: a conversation was left as it was",
					"conv", redact.Line(convID), "err", redact.Line(err.Error()))
			}
		}
	}
	return closed, nil
}
