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
// expiry would hide a pause past its TTL that the sweep has not reached yet. A pending record
// another writer decided first (the lock-free 48 h sweep, or an accept in another process) loses
// its claim on the pause; it is read again, and closed as an accepted one when that is what it
// became.
func (r *Runner) closeParkedTurn(ctx context.Context, convID string, records []toolapprovals.Record, to toolapprovals.Status) error {
	var raced []string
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
			if errors.Is(err, askuser.ErrPauseNotFound) {
				raced = append(raced, rec.ID)
				continue
			}
		case toolapprovals.StatusAccepted:
			err = r.resumeCommitter.CommitParkedOutcome(ctx, rec.ID, toolapprovals.StatusAccepted, to, toolapprovals.CallSucceeded, turn)
			if errors.Is(err, toolapprovals.ErrUnavailable) {
				continue
			}
		}
		if err != nil {
			return fmt.Errorf("close parked call %s as %s: %w", rec.ToolCallID, to, err)
		}
	}
	return r.closeRacedRecords(ctx, convID, raced, to)
}

// closeRacedRecords closes the records whose pending claim another writer won and that it left
// accepted; any other settled state already answers its call. One still pending has no winner:
// its card stays open, so the close fails rather than let the turn go on beside it.
func (r *Runner) closeRacedRecords(ctx context.Context, convID string, raced []string, to toolapprovals.Status) error {
	if len(raced) == 0 {
		return nil
	}
	open, err := r.toolApprovals.Open(ctx, identityctx.IdentityID(ctx), convID)
	if err != nil {
		return fmt.Errorf("read the parked turn's records: %w", err)
	}
	for _, rec := range open {
		if rec.Status == toolapprovals.StatusPending && slices.Contains(raced, rec.ID) {
			return fmt.Errorf("close parked call %s as %s: its pause was claimed while its record is still pending", rec.ToolCallID, to)
		}
	}
	accepted := slices.DeleteFunc(open, func(rec toolapprovals.Record) bool {
		return rec.Status != toolapprovals.StatusAccepted || !slices.Contains(raced, rec.ID)
	})
	return r.closeParkedTurn(ctx, convID, accepted, to)
}

// parkedTurnOutcome is what a turn does about its conversation's open parked turn (P12). The zero
// value is none: there is nothing to run, and the turn runs as it would without one.
type parkedTurnOutcome int

const (
	// parkedTurnReady: the turn runs the accepted calls first, then the model.
	parkedTurnReady parkedTurnOutcome = iota + 1
	// parkedTurnNotReady: a card of the parked turn is still to decide, or the conversation moved on
	// past the turn. The turn ends with no model call and no event.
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
			Scope: rec.Scope, Brief: rec.Brief, Binding: rec.Binding, RanNote: rec.RanNote, PauseToken: rec.PauseToken,
			OperatorEdits: rec.OperatorEdits,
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
//  1. a running record whose call is no longer running becomes unknown;
//  2. an accepted record past the window of its turn's last decision closes as not_run;
//  3. a turn with a message closes the open records as not_run, before its user turn lands, and a
//     branch leaf that named the head before steps 1-3 then names the head after them, so the user
//     turn continues every answer they appended;
//  4. a turn without one runs the accepted calls only when every card of the parked turn is decided
//     and the conversation has not moved on past it (movedOn); anything else runs nothing.
//     An edit closes the parked turn before it forks (CloseParkedTurnForEdit), so a branch re-run
//     never meets an open record off its path. The predicate still reads the path the turn loads,
//     the one ending at the fork's leaf for a branch re-run, and a path that does not reach the
//     parked turn runs as it would without it.
func (r *Runner) prepareParkedTurn(ctx context.Context, convID string, input turnInput) (context.Context, parkedTurnPlan, error) {
	if r.toolApprovals == nil {
		return ctx, parkedTurnPlan{}, nil
	}
	if input.visibleUserMsg != nil {
		return r.prepareForMessage(ctx, convID)
	}
	head := input.branchLeaf
	state, open, err := r.settleParkedTurn(ctx, convID, head, time.Now())
	if err != nil || !open {
		return ctx, parkedTurnPlan{}, err
	}
	if state, open, err = r.answerOwnSettledDrafts(ctx, convID, head, state); err != nil || !open {
		return ctx, parkedTurnPlan{}, err
	}
	anchor, after, onPath, err := r.paths.PathAfter(ctx, convID, head, state.AssistantSeq)
	if err != nil {
		return ctx, parkedTurnPlan{}, fmt.Errorf("read the parked turn's path: %w", err)
	}
	if !onPath {
		return ctx, parkedTurnPlan{}, nil
	}
	if !state.Ready() || movedOn(anchor, after) {
		if err := r.holdSteers(ctx, convID); err != nil {
			return ctx, parkedTurnPlan{}, err
		}
		return ctx, parkedTurnPlan{outcome: parkedTurnNotReady}, nil
	}
	return ctx, parkedTurnPlan{outcome: parkedTurnReady, run: state.accepted()}, nil
}

// answerOwnSettledDrafts answers the parked turn's own drafts whose outcome is settled before the
// turn asks whether every card is decided: an accept whose draft had already expired would
// otherwise find the turn not ready, and run only on a later trigger. It returns the state read
// again when it answered any.
func (r *Runner) answerOwnSettledDrafts(ctx context.Context, convID string, head int, state parkedTurnState) (parkedTurnState, bool, error) {
	if state.PendingCards == 0 {
		return state, true, nil
	}
	answered, err := r.answerSettledDrafts(ctx, convID)
	if err != nil || answered == 0 {
		return state, true, err
	}
	return r.openParkedTurnOn(ctx, convID, head)
}

// prepareForMessage is prepareParkedTurn for a turn with a message: steps 1 to 3, then the leaf
// follows the answers they appended. Steps 1 to 3 read the path written last, where the records
// and their results live (T6-I2), never the message's leaf: a stale tab can name the parked turn
// itself while its call's result already sits after it on the head. A leaf that only records follow
// is on that path, and past preHead when one was written since it was read.
func (r *Runner) prepareForMessage(ctx context.Context, convID string) (context.Context, parkedTurnPlan, error) {
	leaf := branchLeaf(ctx)
	if leaf == 0 {
		return ctx, parkedTurnPlan{}, r.closeParkedTurnForMessage(ctx, convID)
	}
	preHead, err := r.Conv.LatestTurnSeq(ctx, convID)
	if err != nil {
		return ctx, parkedTurnPlan{}, err
	}
	if leaf < preHead {
		if leaf, err = r.Conv.LeafAfterRecords(ctx, convID, leaf); err != nil {
			return ctx, parkedTurnPlan{}, err
		}
	}
	if err := r.closeParkedTurnForMessage(ctx, convID); err != nil {
		return ctx, parkedTurnPlan{}, err
	}
	if leaf < preHead {
		return ctx, parkedTurnPlan{}, nil
	}
	head, err := r.Conv.LatestTurnSeq(ctx, convID)
	if err != nil {
		return ctx, parkedTurnPlan{}, err
	}
	return WithBranchLeaf(ctx, head), parkedTurnPlan{}, nil
}

// CloseParkedTurnForEdit closes the conversation's open parked turn before an edit forks it: an
// edit is a new message (D4.3, amended 2026-11-29). Closing it first, while the parked turn's chain
// is still the turn written last, keeps the not_run answers on that chain; an answer appended after
// the fork would land under the fork. The caller holds the thread lock.
//
// An edit of a turn the conversation does not have closes nothing: the path ending at divergeSeq
// must reach divergeSeq, or the error wraps conversations.ErrTurnNotFound, so a failed edit
// leaves the cards open.
func (r *Runner) CloseParkedTurnForEdit(ctx context.Context, convID string, divergeSeq int) error {
	if r.toolApprovals == nil {
		return nil
	}
	ctx, err := r.scopeContextToConversation(ctx, convID)
	if err != nil {
		return err
	}
	if _, _, _, err := r.paths.PathAfter(ctx, convID, divergeSeq, divergeSeq); err != nil {
		return fmt.Errorf("edit of turn %d: %w", divergeSeq, err)
	}
	// Before the close, whose lost sends the edit was written without knowing of.
	r.gateway.PersonWrote(convID, time.Now())
	return r.closeParkedTurnForMessage(ctx, convID)
}

// closeParkedTurnForMessage is steps 1 to 3 for a message, or an edit, on the path written last.
func (r *Runner) closeParkedTurnForMessage(ctx context.Context, convID string) error {
	if _, open, err := r.settleParkedTurn(ctx, convID, 0, time.Now()); err != nil || !open {
		return err
	}
	return r.closeForMessage(ctx, convID)
}

// movedOn reports whether the conversation went on past the parked turn: a turn after it is
// neither an answer to one of its calls nor an assistant turn with no calls. The latter is a record
// written outside the turn loop (a scheduled run's outcome, a worker's, a notice), which can land
// while the cards wait and answers nothing.
func movedOn(anchor conversations.PathTurn, after []conversations.PathTurn) bool {
	return slices.ContainsFunc(after, func(t conversations.PathTurn) bool {
		answer := t.Role == llm.RoleTool && slices.Contains(anchor.Calls, t.ToolCallID)
		record := t.Role == llm.RoleAssistant && len(t.Calls) == 0
		return !answer && !record
	})
}

// settleParkedTurn is steps 1 and 2 of prepareParkedTurn, which a wake also runs before it decides
// whether to deliver its steer. It returns the state left once they ran, read on the path ending
// at head, the one the turn loads.
func (r *Runner) settleParkedTurn(ctx context.Context, convID string, head int, now time.Time) (parkedTurnState, bool, error) {
	state, open, err := r.openParkedTurnOn(ctx, convID, head)
	if err != nil || !open {
		return state, open, err
	}
	state, open, _, err = r.settleOpenTurn(ctx, convID, head, state, now)
	return state, open, err
}

// settleOpenTurn is settleParkedTurn once state, the open parked turn on the path ending at head,
// has been read. moved counts the records it took out of accepted or running itself.
func (r *Runner) settleOpenTurn(ctx context.Context, convID string, head int, state parkedTurnState, now time.Time) (_ parkedTurnState, open bool, moved int, _ error) {
	if slices.ContainsFunc(state.Records, func(rec toolapprovals.Record) bool { return rec.Status == toolapprovals.StatusRunning }) {
		recovered, err := r.recoverRunning(ctx, convID, head, state)
		moved += recovered
		if err != nil {
			return state, true, moved, err
		}
		if state, open, err = r.openParkedTurnOn(ctx, convID, head); err != nil || !open {
			return state, open, moved, err
		}
	}
	closed, err := r.closeLapsedAccepted(ctx, convID, state, now)
	moved += closed
	if err != nil || closed == 0 {
		return state, true, moved, err
	}
	state, open, err = r.openParkedTurnOn(ctx, convID, head)
	return state, open, moved, err
}

// recoverRunning is step 1 (D4.1): a call that started and left no result was interrupted, and is
// answered with the unknown text. One whose answer is on the path had gone to the background when the
// process that ran it died (inBackground leaves a live one out): its record ends unknown, and the
// answer it has stands. Nothing runs either again.
// The store's answer is conversation-wide, and call ids repeat across rounds, so when the run's path
// reaches the parked turn the result must be on it. A record another process moved between the
// read and the move is that process's to answer, as in closeParkedTurn. It returns the number of
// records it moved.
func (r *Runner) recoverRunning(ctx context.Context, convID string, head int, state parkedTurnState) (int, error) {
	owner := identityctx.IdentityID(ctx)
	_, after, onPath, err := r.paths.PathAfter(ctx, convID, head, state.AssistantSeq)
	if err != nil {
		return 0, fmt.Errorf("read the parked turn's path: %w", err)
	}
	moved := 0
	for _, rec := range state.Records {
		if rec.Status != toolapprovals.StatusRunning {
			continue
		}
		committed, err := r.toolApprovals.ResultCommitted(ctx, owner, rec)
		if err != nil {
			return moved, fmt.Errorf("read the result of parked call %s: %w", rec.ToolCallID, err)
		}
		if committed && onPath {
			committed = slices.ContainsFunc(after, func(t conversations.PathTurn) bool {
				return t.Role == llm.RoleTool && t.ToolCallID == rec.ToolCallID
			})
		}
		if committed {
			err = r.toolApprovals.Finish(ctx, owner, rec.ID, toolapprovals.CallUnknown)
		} else {
			err = r.resumeCommitter.CommitParkedOutcome(ctx, rec.ID, toolapprovals.StatusRunning, toolapprovals.StatusUnknown, toolapprovals.CallUnknown,
				conversations.AppendTurnParams{
					ConversationID: convID, Role: llm.RoleTool, ToolCallID: rec.ToolCallID,
					Content: unknownText(rec),
				})
		}
		if errors.Is(err, toolapprovals.ErrUnavailable) {
			continue
		}
		if err != nil {
			return moved, fmt.Errorf("recover parked call %s: %w", rec.ToolCallID, err)
		}
		if tool, known := r.registry.Get(rec.ToolName); known && rec.MessageFields != nil {
			r.gateway.SendUnconfirmed(ctx, convID, tool.Spec(), rec.ExecuteArgs)
		}
		moved++
	}
	r.releaseIfClosed(ctx, convID)
	return moved, nil
}

// closeLapsedAccepted is step 2 (D21): once every card of the turn is decided, its accepted calls
// wait at most AcceptedRunWindow from the last decision, then close as not_run. A turn with a card
// still pending has no window running.
func (r *Runner) closeLapsedAccepted(ctx context.Context, convID string, state parkedTurnState, now time.Time) (int, error) {
	accepted := state.accepted()
	if !state.Ready() || len(accepted) == 0 || now.Sub(state.LastDecidedAt) <= AcceptedRunWindow {
		return 0, nil
	}
	if err := r.closeParkedTurn(ctx, convID, accepted, toolapprovals.StatusNotRun); err != nil {
		return 0, err
	}
	r.releaseIfClosed(ctx, convID)
	return len(accepted), nil
}

// closeForMessage is step 3: a new message moves the conversation on, so the parked turn's calls
// that have not run close as not_run, answered before the user turn lands.
func (r *Runner) closeForMessage(ctx context.Context, convID string) error {
	open, err := r.toolApprovals.Open(ctx, identityctx.IdentityID(ctx), convID)
	if err != nil {
		return fmt.Errorf("read the parked turn's records: %w", err)
	}
	if err := r.closeParkedTurn(ctx, convID, open, toolapprovals.StatusNotRun); err != nil {
		return err
	}
	r.releaseIfClosed(ctx, convID)
	return nil
}

// settleStaleRecords is the sweep's half of D21 and D4.1 for the context's identity: an accepted
// call whose turn is fully decided and whose window lapsed is closed as not_run, and a running
// call left by a crash or a killed process is recovered as unknown. It settles a conversation only
// while no turn holds its lock: a live turn's prelude runs under that lock and settles its own
// records, so a free lock means nothing of the conversation is running in this process.
// StaleAccepted's candidates are read by decision time; the turn's own state decides.
func (r *Runner) settleStaleRecords(ctx context.Context, now time.Time) (int, error) {
	owner := identityctx.IdentityID(ctx)
	if r.toolApprovals == nil || owner == "" {
		return 0, nil
	}
	stale, err := r.toolApprovals.StaleAccepted(ctx, owner, now.Add(-AcceptedRunWindow))
	if err != nil {
		return 0, fmt.Errorf("settle stale tool approval records: %w", err)
	}
	running, err := r.toolApprovals.Running(ctx, owner)
	if err != nil {
		return 0, fmt.Errorf("settle stale tool approval records: %w", err)
	}
	var convs []string
	for _, rec := range slices.Concat(stale, running) {
		if !slices.Contains(convs, rec.ConversationID) {
			convs = append(convs, rec.ConversationID)
		}
	}
	settled := 0
	for _, convID := range convs {
		n, err := r.settleIdleConversation(ctx, convID, now)
		settled += n
		if err != nil {
			slog.Warn("settle stale tool approval records: a conversation was left as it was",
				"conv", redact.Line(convID), "err", redact.Line(err.Error()))
		}
	}
	return settled, nil
}

// settleIdleConversation settles the conversation's open parked turn when no turn holds its
// lock, and counts the records it took out of accepted or running.
func (r *Runner) settleIdleConversation(ctx context.Context, convID string, now time.Time) (int, error) {
	unlock, ok := r.TryLockThread(ctx, convID)
	if !ok {
		return 0, nil
	}
	defer unlock()
	state, open, err := r.openParkedTurnOn(ctx, convID, 0)
	if err != nil || !open {
		return 0, err
	}
	_, _, moved, err := r.settleOpenTurn(ctx, convID, 0, state, now)
	return moved, err
}
