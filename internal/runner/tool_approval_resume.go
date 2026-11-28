package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// toolApprovalDecision is a claim's answer to the record of the call its pause parked (D2). The
// committer decides the record before it claims the pause, in the same transaction, and keeps
// the record it decided in decided.
type toolApprovalDecision struct {
	to    toolapprovals.Status
	scope gateway.ApprovalScope
	// operator marks an operator's answer, which names its identity on the record.
	operator bool
	decided  toolapprovals.Record
}

// toolApprovalStatus is the record state each answer of a resume claim gives a parked call. A
// cancel never claims one pause: it closes the whole parked turn (closeParkedTurn).
var toolApprovalStatus = map[string]toolapprovals.Status{
	askuser.ActionAccept:  toolapprovals.StatusAccepted,
	askuser.ActionDecline: toolapprovals.StatusDeclined,
	askuser.ActionExpired: toolapprovals.StatusExpired,
}

// toolApprovalDecisionFor is the decision an answer to a tool_approval pause carries, nil for
// any other pause. It goes by the pause's type, never by the wiring: a committer without the
// record store then refuses the claim instead of resuming the pause and leaving its record
// pending. The scope is read from the answer as the surface sent it, against the options the
// pause stored.
func toolApprovalDecisionFor(pending askuser.Pending, resp ResponseInput) *toolApprovalDecision {
	if !approvaltext.IsToolApproval(pending.ResumeContext) {
		return nil
	}
	d := &toolApprovalDecision{to: toolApprovalStatus[resp.Action], operator: resp.Action != askuser.ActionExpired}
	if d.to == toolapprovals.StatusAccepted {
		d.scope = gateway.ScopeForAnswer(pending.Options, resp.Content)
	}
	return d
}

// toolApprovalAnswer is the tool result a decline or an expiry gives the parked call (D12), and
// "" for any other pause or answer: an accepted call gets its result when it runs.
func toolApprovalAnswer(pending askuser.Pending, resp ResponseInput) string {
	if !approvaltext.IsToolApproval(pending.ResumeContext) {
		return ""
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(pending.ResumeContext, &fields)
	tool := approvaltext.RootString(fields, "tool")
	card, _ := approvaltext.FromContext(pending.Question, pending.ResumeContext)
	switch resp.Action {
	case askuser.ActionDecline:
		return declinedText(tool, approvaltext.Brief(card), resp.Content)
	case askuser.ActionExpired:
		return expiredText(tool, approvaltext.Brief(card))
	default:
		return ""
	}
}

// appendsAnswer reports whether committing the claim appends its answer turn. A durable worker
// owns its transcript, and an accepted parked call is answered by its own result when it runs.
func (c ResumeClaim) appendsAnswer() bool {
	return c.OwningWorkerID == "" && (c.toolApproval == nil || c.toolApproval.to != toolapprovals.StatusAccepted)
}

// lockParkRound takes the thread lock for the resolve of a pause a park round writes (D2): the
// round commits its pauses before its siblings run, so an answer given meanwhile would start a
// continuation the live turn refuses and leave the record accepted. The pause type is the
// discriminator because no pause row records whether its turn was a park round.
func (r *Runner) lockParkRound(ctx context.Context, convID string, pendings ...askuser.Pending) (func(), error) {
	if threadLockHeld(ctx) || !slices.ContainsFunc(pendings, isParkRoundPause) {
		return func() {}, nil
	}
	unlock, ok := r.TryLockThread(ctx, convID)
	if !ok {
		return nil, ErrThreadBusy
	}
	return unlock, nil
}

func isParkRoundPause(p askuser.Pending) bool {
	return approvaltext.IsToolApproval(p.ResumeContext) || scheduledApprovalContext(p) != nil
}

// recordToolApprovalGrants records the session or always grant of each accepted parked call,
// after the resolve commit and before the continuation runs the call (D13). A grant answers only
// the gateway's need; RecordGrant records nothing for a record without a grant subject.
func (r *Runner) recordToolApprovalGrants(ctx context.Context, claims ...ResumeClaim) {
	identity := identityctx.IdentityID(ctx)
	for _, c := range claims {
		if c.toolApproval == nil || c.toolApproval.to != toolapprovals.StatusAccepted {
			continue
		}
		rec := c.toolApproval.decided
		r.gateway.RecordGrant(ctx, gateway.GrantRequest{
			ConversationID: rec.ConversationID, IdentityID: identity, OperatorID: identity,
			Tool: rec.GrantTool, Action: rec.GrantAction, Scope: gateway.ApprovalScope(rec.Scope),
		})
	}
}

// cancelParkedTurn closes the conversation's open records as cancelled before a cancel, a Stop
// or a delete resolves its pauses in bulk (D4.6, P11): migration 0160's trigger refuses that
// bulk resolve while a record is pending, and an accepted call must not run once the operator
// ended the turn. A context without an identity sees none of the conversation's pauses either.
func (r *Runner) cancelParkedTurn(ctx context.Context, owner, convID string) error {
	if r.toolApprovals == nil || owner == "" {
		return nil
	}
	records, err := r.toolApprovals.Open(ctx, owner, convID)
	if err != nil {
		return fmt.Errorf("read the parked turn's records: %w", err)
	}
	return r.closeParkedTurn(ctx, convID, records, toolapprovals.StatusCancelled)
}
