package gateway

import (
	"context"
	"encoding/json"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
)

type reviewedMessageDraftKey struct{}

// WithReviewedMessageDraft carries the server-side one-send claim to the agent's
// normal gateway execution path. No model field can set this context value.
func WithReviewedMessageDraft(ctx context.Context, claim messagedrafts.Draft) context.Context {
	return context.WithValue(ctx, reviewedMessageDraftKey{}, claim)
}

func reviewedMessageClaim(ctx context.Context) (messagedrafts.Draft, bool) {
	claim, ok := ctx.Value(reviewedMessageDraftKey{}).(messagedrafts.Draft)
	return claim, ok
}

// decideMessage is what a message that leaves needs on every profile, before the policy shortcuts:
// one of the claim of its scheduled review, the approval of this very call, a longer permission or
// its task's consent. A claimed send stops here: it skips generic standing approvals, but still
// enters the normal operation registry and reservation ledger under a strict profile. For any other,
// a strict profile goes on to needFor, which reads the rest; off it, nothing else would, so the
// approval or the consent is read here.
func (g *Gateway) decideMessage(ctx context.Context, spec tools.Spec, args json.RawMessage, key ReservationKey, check consentCheck) (Verdict, bool) {
	if claim, present := reviewedMessageClaim(ctx); present {
		return g.decideReviewedMessage(ctx, spec, args, key, claim), true
	}
	if code, reason := g.neverSends(ctx, key.ConversationID, spec, args); code != "" {
		return g.refuseMessage(ctx, spec, args, key, code, reason), true
	}
	if g != nil && g.profile.Strict() || check.covers() || MessageFields(spec, args) == nil {
		return Verdict{}, false
	}
	if _, accepted := approvedCall(ctx, spec, args, key); accepted {
		return Verdict{}, false
	}
	return g.refuseMessage(ctx, spec, args, key, RefusalNotParked, approvalNotParkedReason), true
}

// neverSends is the refusal of a send no approval lets through, "" for any other call: one whose
// server does not say which of its tools send a message, as an older image does not, and one that
// repeats a message that may have gone out.
func (g *Gateway) neverSends(ctx context.Context, conversationID string, spec tools.Spec, args json.RawMessage) (code, reason string) {
	switch {
	case messagedrafts.MaySend(spec) && !spec.DeclaresMessage:
		return RefusalMessageReview, undeclaredSendReason
	case MessageFields(spec, args) != nil && g.repeatsUnconfirmed(ctx, conversationID, spec, args):
		return RefusalUnconfirmedSend, unconfirmedSendReason
	default:
		return "", ""
	}
}

const (
	undeclaredSendReason = "this server does not say which of its tools send a message, so Aura runs none of them that may. " +
		"It needs an update: tell the person; do not retry"
	unconfirmedSendReason = "an earlier message to this recipient may have gone out and nothing confirmed it, so this one was not sent. " +
		"Tell the person; send again only if they ask for it"
	sentAlreadyReason = "this very message had just gone out, so it was not sent twice"
)

// decideReviewedMessage lets a claimed draft through if this is exactly the send it was claimed for.
func (g *Gateway) decideReviewedMessage(ctx context.Context, spec tools.Spec, args json.RawMessage, key ReservationKey, claim messagedrafts.Draft) Verdict {
	target, protected := messagedrafts.TrustedOutboundTarget(spec)
	if !protected || !claim.MatchesDispatch(identityctx.IdentityID(ctx), spec.Name, target, args) ||
		key.ConversationID != claim.ConversationID || key.ToolCallID != claim.ToolCallID || key.RequestID != claim.ID {
		return g.refuseMessage(ctx, spec, args, key, RefusalMessageReview, "message review required or claim mismatch")
	}
	if g == nil || !g.profile.Strict() {
		return Verdict{Decision: Allow, Reason: "reviewed message claim"}
	}
	spec.Mutating = true
	spec.Destructive = true
	tier := classify(spec, args)
	operationVerdict, proceed := g.beginOperation(ctx, spec, args, key, tier)
	if !proceed {
		return operationVerdict
	}
	verdict := g.reserve(ctx, spec, args, key, tier, claim.IdentityID, "", "")
	verdict.OperationDecision = operationVerdict.OperationDecision
	verdict.OperationClaimToken = operationVerdict.OperationClaimToken
	return verdict
}

// refuseMessage is the policy's answer to a send nothing lets through. On a strict
// profile it is recorded like the other two refusals: a headless job has no Runner writing its
// own row, so without the deny fact an injected send left no trace in the ledger (measured
// 2026-10-31, docs/superpowers/verification/2026-10-31-briefing-model-in-the-loop.md).
func (g *Gateway) refuseMessage(ctx context.Context, spec tools.Spec, args json.RawMessage, key ReservationKey, code, reason string) Verdict {
	tier := classify(spec, args)
	verdict := Verdict{Decision: Deny, Tier: tier, Reason: reason, Refusal: true, RefusalCode: code}
	if g != nil && g.profile.Strict() {
		g.recordDenyFact(ctx, spec, key, tier, verdict.Reason, map[string]any{"reason": code})
	}
	return verdict
}
