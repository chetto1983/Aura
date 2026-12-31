// review.go is the decide-only half of the gateway: what Decide would conclude about a call,
// read without acquiring an operation, reserving or recording a fact.
// Decide acts on that reading; Review turns it into the card a parked call shows.
package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/scoring"
)

// Review is the gateway's answer to "does this call need the operator?". When Needed, it
// carries the card: the question, its presentation and the scope options the operator
// chooses from, and the subject a session or always answer is keyed on. MessageFields is what the
// operator may correct before the call is sent (MessageFields).
//
// Denied reports that Decide would refuse the call at its dispatch, so a tool's own review
// never parks a call that could not run (L4).
type Review struct {
	Needed, Denied             bool
	Tier                       scoring.RiskTier
	Question                   string
	Presentation               approvaltext.Presentation
	Options                    []ScopeOption
	SubjectTool, SubjectAction string
	MessageFields              []string
}

// needKind is what the decide-only reading concluded, one value per exit of Decide's order.
type needKind int

const (
	// needNone: nothing stops the call. A read-only call gets a decision fact, a write is reserved.
	needNone needKind = iota
	needDeniedByPolicy
	needNoApprover
	// needAllowed: an operator's accept or a standing grant already answered the question.
	needAllowed
	// needApproval: the operator must be asked.
	needApproval
)

// refused reports the readings Decide answers with a refusal: a deny policy and a gated call
// nobody can approve.
func (k needKind) refused() bool {
	return k == needDeniedByPolicy || k == needNoApprover
}

type need struct {
	kind       needKind
	spec       tools.Spec // Mutating as Decide treats it
	tier       scoring.RiskTier
	subject    grantSubject
	policy     Policy
	operatorID string
	scope      ApprovalScope
}

// callNeed is what a call needs before its dispatch: needFor's reading on a strict profile, and off
// it, or with no gateway, only what a message needs.
func (g *Gateway) callNeed(ctx context.Context, spec tools.Spec, rawArgs json.RawMessage, key ReservationKey, consented bool) need {
	if g != nil && g.profile.Strict() {
		return g.needFor(ctx, spec, rawArgs, key, consented)
	}
	return messageNeed(ctx, spec, rawArgs, key, consented)
}

// needFor reads policy, grants and the accept in Decide's order, and writes nothing. consented
// is whether a run's consent covers the call (consentCheck.covers), read once by the caller. A
// deny policy and a call that needs a person still refuse a call the consent lists.
//
// The hard deny comes first among the gated steps (WR-01): under server_production a gated
// call is refused before any authorization or grant is read. A run with no responder reads
// only the "always" grant (ADR 0041, amendment 2026-11-29).
//
// An ungated write still reads the accept, only to name the operator on its reservation: a
// tool-sourced approval is for a call the tier does not gate. The accept never turns a refusal
// into an allow.
func (g *Gateway) needFor(ctx context.Context, spec tools.Spec, rawArgs json.RawMessage, key ReservationKey, consented bool) need {
	n := need{tier: classify(spec, rawArgs), subject: subjectFor(spec, rawArgs)}
	if spec.Destructive {
		spec.Mutating = true
	}
	n.policy = g.policyFor(ctx, identityctx.IdentityID(ctx), n.subject)
	if n.policy == PolicyAsk {
		spec.Mutating = true
	}
	n.spec = spec
	switch {
	case n.policy == PolicyDeny:
		n.kind = needDeniedByPolicy
	case !spec.Mutating:
		n.kind = needNone
	case consented && n.policy != PolicyAsk:
		// The operator approved this destructive subject on the task's card. An ask policy
		// is them asking to be asked at every call, which a card answered once does not.
		n.kind, n.scope = needAllowed, ScopeConsent
	case !gated(n.tier) && n.policy != PolicyAsk:
		n.kind = needNone
		if call, ok := approvedCall(ctx, spec, rawArgs, key); ok {
			n.operatorID, n.scope = call.OperatorID, ApprovalScope(call.Scope)
		}
	default:
		g.gatedNeed(ctx, rawArgs, key, &n)
	}
	return n
}

// gatedNeed is step 7 of Decide's order for a call the tier or an ask policy gates.
// Neither caller reads needFor on a profile that is not Strict, so here !GrantsApply is
// server_production: the profile that trusts no approver.
func (g *Gateway) gatedNeed(ctx context.Context, rawArgs json.RawMessage, key ReservationKey, n *need) {
	if !GrantsApply(g.profile) {
		n.kind = needNoApprover
		return
	}
	// An accept and a session grant are read only under a responder: a job's ledger key is its
	// origin conversation, so a "this conversation" answer would reach every later job.
	if responderPresent(ctx) {
		if call, ok := approvedCall(ctx, n.spec, rawArgs, key); ok {
			n.kind, n.operatorID, n.scope = needAllowed, call.OperatorID, ApprovalScope(call.Scope)
			return
		}
		if r, ok := g.approvals.SessionGrant(key.ConversationID, n.subject); ok && r.Approved {
			n.kind, n.operatorID, n.scope = needAllowed, r.OperatorID, ScopeSession
			return
		}
	}
	// Standing grants are keyed on the subject, never on the arguments, and reading one does
	// not spend it. "Always" is the person's answer with or without them on the run, except in a
	// scheduled job, whose destructive calls its own consent already decided (decideConsent). It
	// does not answer an ask, because who set that policy asked to be asked.
	if identityID := identityctx.IdentityID(ctx); n.policy != PolicyAsk && g.alwaysGranted(ctx, identityID, n.subject) {
		n.kind, n.operatorID, n.scope = needAllowed, identityID, ScopeAlways
		return
	}
	// A synchronous swarm worker inherits the turn's responder and has nobody on it.
	if !personPresent(ctx) {
		n.kind = needNoApprover
		return
	}
	n.kind = needApproval
}

// approvedCall is the operator's accept of exactly this call: the reservation key's
// conversation and call id, the tool's name and its arguments' fingerprint.
func approvedCall(ctx context.Context, spec tools.Spec, rawArgs json.RawMessage, key ReservationKey) (tools.ApprovedCall, bool) {
	call, ok := tools.ApprovedCallFor(ctx)
	if !ok || call.ConversationID != key.ConversationID || call.ToolCallID != key.ToolCallID || !call.Authorizes(spec.Name, rawArgs) {
		return tools.ApprovedCall{}, false
	}
	return call, true
}

var errInvalidCard = errors.New("gateway: the approval card for this call is not valid")

// Review reports whether the call needs the operator and, if so, the card to park it with.
// It reserves nothing and records nothing; the call's dispatch decides again after the
// accept. A message that repeats an unconfirmed one is denied with no card. On a profile that is
// not Strict only a message needs one (messageNeed). The card shows every argument's value, a
// writeOnly one masked, except the ids whose names it shows (renderCardArgs); what runs is pinned by
// the stored fingerprint of the whole call. The describer is asked only for a call that needs the
// operator. Its error, like errInvalidCard for a call whose card would not be valid, parks nothing:
// the caller refuses the call with the error's text, and the call is never dispatched.
func (g *Gateway) Review(ctx context.Context, spec tools.Spec, raw json.RawMessage, key ReservationKey, describer tools.ApprovalDescriber) (Review, error) {
	if g == nil {
		return Review{}, nil
	}
	fields := MessageFields(spec, raw)
	if fields != nil && g.repeatsUnconfirmed(ctx, key.ConversationID, spec, raw) {
		return Review{Tier: classify(spec, raw), Denied: true}, nil
	}
	consented := readConsent(ctx, spec, raw).covers()
	n := g.callNeed(ctx, spec, raw, key, consented)
	if n.kind != needApproval {
		return Review{Tier: n.tier, Denied: n.kind.refused()}, nil
	}
	target, err := describeTarget(ctx, describer, raw)
	if err != nil {
		return Review{Tier: n.tier}, err
	}
	args, err := renderCardArgs(n.spec, raw, target != "")
	if err != nil {
		return Review{Tier: n.tier}, errInvalidCard
	}
	card := approvaltext.Presentation{Key: approvaltext.GatewayKey, Params: map[string]string{
		"tool": n.spec.Name, "risk": string(n.tier), "args": args.Text,
	}}
	if fields != nil {
		card.Message = true
		if n.spec.MessageKind != "" {
			card.Params["kind"] = n.spec.MessageKind
		}
	}
	if args.OmittedChars > 0 {
		card.Params["omitted"] = strconv.Itoa(args.OmittedChars)
	}
	if args.OmittedArgs > 0 {
		card.Params["omitted_args"] = strconv.Itoa(args.OmittedArgs)
	}
	if target != "" {
		card.Params["target"] = target
	}
	if !approvaltext.Valid(card) {
		return Review{Tier: n.tier}, errInvalidCard
	}
	options := scopeOptions(n.subject, n.policy)
	switch {
	case !GrantsApply(g.profile):
		options = options[:1] // RecordGrant keeps nothing longer than once here
	case sessionScopeOff(ctx):
		options = slices.DeleteFunc(options, func(o ScopeOption) bool {
			return o.Value == scopeOptionValue(ScopeSession, n.subject)
		})
	}
	return Review{
		Needed:        true,
		Tier:          n.tier,
		Question:      CardQuestion(card),
		Presentation:  card,
		Options:       options,
		SubjectTool:   n.subject.Tool,
		SubjectAction: n.subject.Action,
		MessageFields: fields,
	}, nil
}
