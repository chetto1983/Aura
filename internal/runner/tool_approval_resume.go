package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/redact"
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
	// edits are the texts an accept changes (applyEditsTx), and card the context of the pause that
	// shows them, read before the decision: only an edit rewrites it, in the transaction that also
	// resumes the pause.
	edits   map[string]string
	card    json.RawMessage
	decided toolapprovals.Record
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
		d.edits, d.card = resp.Edits, pending.ResumeContext
	}
	return d
}

// retiredChallengeTypes are the resume-context types of the challenges the model used to
// relay, whose host-side half is gone (D15, AD-M5). A pause of one that exists at upgrade
// resolves expired with legacyText: nothing is left to honour an accept.
var retiredChallengeTypes = map[string]bool{
	"gateway_approval": true, "shell_exec_approval": true, "plugin_pack_approval": true, "task_cancel_approval": true,
}

// retiredChallengeType reports whether pending is a pause of a retired challenge, read by the
// exact root key, as every resume-context reader does.
func retiredChallengeType(pending askuser.Pending) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(pending.ResumeContext, &fields) != nil {
		return false
	}
	return retiredChallengeTypes[approvaltext.RootString(fields, "type")]
}

// answerFromRecord gives a decline or an expiry of a parked call its D12 answer, naming the
// tool and brief its record stores, the source closeParkedTurn reads too. A claim whose pause
// has no open record keeps its generic answer: the committer refuses it before writing it.
func (r *Runner) answerFromRecord(ctx context.Context, claim *ResumeClaim, pending askuser.Pending, resp ResponseInput) error {
	owner := identityctx.IdentityID(ctx)
	if claim.toolApproval == nil || r.toolApprovals == nil || owner == "" ||
		(resp.Action != askuser.ActionDecline && resp.Action != askuser.ActionExpired) {
		return nil
	}
	records, err := r.toolApprovals.Open(ctx, owner, pending.ConversationID)
	if err != nil {
		return fmt.Errorf("read the parked call's record: %w", err)
	}
	i := slices.IndexFunc(records, func(rec toolapprovals.Record) bool { return rec.PauseToken == claim.Token })
	if i < 0 {
		return nil
	}
	text := expiredText(records[i].ToolName, records[i].Brief)
	if resp.Action == askuser.ActionDecline {
		text = withVisibleReply(pending, resp, declinedText(records[i].ToolName, records[i].Brief, resp.Content))
	}
	claim.Turn.Content, claim.Answer.Content = text, text
	return nil
}

// appendsAnswer reports whether committing the claim appends its answer turn. A durable worker
// owns its transcript, and an accepted parked call is answered by its own result when it runs.
func (c ResumeClaim) appendsAnswer() bool {
	return c.OwningWorkerID == "" && (c.toolApproval == nil || c.toolApproval.to != toolapprovals.StatusAccepted)
}

// lockParkRound takes the thread lock for the resolve of a pause a park round writes (D2): the
// round commits its pauses before its siblings run, so an answer given meanwhile would start a
// continuation the live turn refuses and leave the record accepted. The pause type is the
// discriminator because no pause row records whether its turn was a park round. The context it
// returns is marked as holding the lock when it does.
func (r *Runner) lockParkRound(ctx context.Context, convID string, pendings ...askuser.Pending) (context.Context, func(), error) {
	if !slices.ContainsFunc(pendings, isParkRoundPause) {
		return ctx, func() {}, nil
	}
	return r.lockUnlessHeld(ctx, convID)
}

func isParkRoundPause(p askuser.Pending) bool {
	_, scheduled := ScheduledApprovalTaskID(p.ResumeContext)
	return approvaltext.IsToolApproval(p.ResumeContext) || scheduled
}

// recordToolApprovalGrants records the session or always grant of each accepted parked call,
// after the resolve commit and before the continuation runs the call (D13). A grant answers the
// gateway's need, and a tool's own need only where the tool names a standing action (the shell's
// destructive command, spec 2026-11-29 "always" amendment); RecordGrant records nothing for a
// record without a grant subject. The accept stored the narrowest scope (storedScope), and only
// the scope that took effect widens it, which the call's reservation reports (T5-Q3). A failed
// widen, or a crash before it, under-reports the scope and never reports one no grant backs; the
// failure is logged.
func (r *Runner) recordToolApprovalGrants(ctx context.Context, claims ...ResumeClaim) {
	identity := identityctx.IdentityID(ctx)
	for _, c := range claims {
		if c.toolApproval == nil || c.toolApproval.to != toolapprovals.StatusAccepted {
			continue
		}
		rec := c.toolApproval.decided
		effective := r.gateway.RecordGrant(r.grantContext(ctx, rec.ConversationID, c.toolApproval.scope), gateway.GrantRequest{
			ConversationID: rec.ConversationID, IdentityID: identity, OperatorID: identity,
			Tool: rec.GrantTool, Action: rec.GrantAction, Title: rec.Title, Scope: c.toolApproval.scope,
		})
		if string(effective) == rec.Scope || r.toolApprovals == nil {
			continue
		}
		if err := r.toolApprovals.SetScope(ctx, identity, rec.ID, string(effective)); err != nil {
			slog.Warn("runner: the accepted call's record keeps the narrowest scope",
				"tool_call_id", rec.ToolCallID, "effective", effective, "err", err)
		}
	}
}

// grantContext is ctx as RecordGrant reads it: a grant longer than once is recorded knowing whether
// its chat ever ends, and a chat that cannot be read counts as one that never does.
func (r *Runner) grantContext(ctx context.Context, convID string, scope gateway.ApprovalScope) context.Context {
	if scope == gateway.ScopeOnce {
		return ctx
	}
	scoped, err := r.scopeContextToConversation(ctx, convID)
	if err != nil {
		slog.Warn("runner: the chat of an approval cannot be read; the answer is not kept for the conversation",
			"conv", redact.Line(convID), "err", err)
		return gateway.WithoutSessionScope(ctx)
	}
	return scoped
}

// storedScope is the scope the decide transaction writes: the narrowest for an accept, since the
// grant that may widen it is recorded only after the commit (D13).
func (d *toolApprovalDecision) storedScope() string {
	if d.to != toolapprovals.StatusAccepted {
		return ""
	}
	return string(gateway.ScopeOnce)
}

// releaseAfterClaims gives the held steers back once the claims closed the last thing keeping
// them waiting: a decline or an expiry of the turn's last card, or a draft's review.
func (r *Runner) releaseAfterClaims(ctx context.Context, convID string, claims ...ResumeClaim) {
	if slices.ContainsFunc(claims, func(c ResumeClaim) bool { return c.toolApproval != nil || c.draftReview }) {
		r.releaseIfClosed(ctx, convID)
	}
}

// cancelParkedTurn closes the conversation's open records as cancelled before a cancel, a Stop
// or a delete resolves its pauses in bulk (D4.6, P11): migration 0160's trigger refuses that
// bulk resolve while a record is pending, and an accepted call must not run once the operator
// ended the turn. A context without an identity sees none of the conversation's pauses either.
// The records are read and closed as owner: a delete names the owner, and its context need not
// carry that identity (a cockpit without a principal deletes as the local identity).
func (r *Runner) cancelParkedTurn(ctx context.Context, owner, convID string) error {
	if r.toolApprovals == nil || owner == "" {
		return nil
	}
	ctx = identityctx.WithIdentityID(ctx, owner)
	records, err := r.toolApprovals.Open(ctx, owner, convID)
	if err != nil {
		return fmt.Errorf("read the parked turn's records: %w", err)
	}
	if err := r.closeParkedTurn(ctx, convID, records, toolapprovals.StatusCancelled); err != nil {
		return err
	}
	r.releaseIfClosed(ctx, convID)
	return nil
}
