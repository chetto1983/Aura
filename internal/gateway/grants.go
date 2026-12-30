// grants.go holds the durable half of amendment #127: the narrow seam the ScopeAlways
// grants are read and written through, and RecordGrant, which records the standing part of
// an operator's accept.
//
// ScopeOnce covers the accepted call alone, and ScopeSession lives in GatewayApprovals'
// memory — losing it to a restart costs the operator one extra approval, which is the right
// failure. ScopeAlways is
// the one an operator expects to survive a restart, so it is the only one that reaches
// Postgres, and it is identity-scoped: a grant is a statement by a principal about their own
// agent, never a property of the process.
package gateway

import (
	"context"
	"log/slog"

	"github.com/chetto1983/aura/internal/config"
)

// grantStore is the durable ScopeAlways seam. *approvalgrants.Store satisfies it. It is
// deliberately narrower than the store: list and revoke are operator verbs the CLI calls
// directly, and the gateway has no business holding them.
type grantStore interface {
	Grant(ctx context.Context, identityID, tool, action, title, grantedBy string) error
	Has(ctx context.Context, identityID, tool, action string) (bool, error)
}

// SetGrantStore wires the durable ScopeAlways store. Nil leaves the gateway with the two
// in-memory scopes only, which is the correct dev/standalone posture: without a store an
// "always" accept degrades to what recordSessionGrant keeps rather than silently vanishing.
func (g *Gateway) SetGrantStore(s grantStore) {
	if g != nil {
		g.grants = s
	}
}

// alwaysGranted reports whether identityID holds a durable grant for subject. A missing
// store, an empty identity, or a store error is NOT a grant: the call falls through to the
// operator's card, which is the fail-closed direction. The error is logged rather than
// returned because a policy READ failing must not fail the turn — it must fail to the prompt.
func (g *Gateway) alwaysGranted(ctx context.Context, identityID string, subject grantSubject) bool {
	if g == nil || g.grants == nil || identityID == "" || subject.Tool == "" {
		return false
	}
	ok, err := g.grants.Has(ctx, identityID, subject.Tool, subject.Action)
	if err != nil {
		// A done ctx is the run ending, not a store failure: Decide answers the call as not run.
		if ctx.Err() == nil {
			slog.Warn("gateway: always-grant lookup failed; falling through to approval",
				"identity_id", identityID, "tool", subject.Tool, "action", subject.Action, "err", err)
		}
		return false
	}
	return ok
}

// GrantRequest is the standing part of one operator accept: the scope they chose for the
// subject, in the conversation it was given, by whom, for which identity. Title is the accepted
// card's tool title, which an always grant keeps for its listing.
type GrantRequest struct {
	ConversationID, IdentityID, OperatorID, Tool, Action, Title string
	Scope                                                       ApprovalScope
}

// GrantsApply reports whether a profile records and reads session and always grants. Only
// single_user_hardened does: dev and local_trusted ask about a message alone, each time, and
// server_production refuses every gated call before a grant is read (WR-01).
func GrantsApply(profile config.RuntimeProfile) bool {
	return profile == config.ProfileSingleUserHardened
}

// RecordGrant records the session or always grant an accept carries and returns the scope
// that took effect. ScopeOnce, or any other value, records nothing: the accept itself covers
// the one call. Only a profile where GrantsApply records one. A grant is keyed on its
// conversation and its subject, so a request without either records nothing and reports
// ScopeOnce.
func (g *Gateway) RecordGrant(ctx context.Context, r GrantRequest) ApprovalScope {
	if g == nil || !GrantsApply(g.profile) || r.ConversationID == "" || r.Tool == "" {
		return ScopeOnce
	}
	subject := grantSubject{Tool: r.Tool, Action: r.Action}
	switch r.Scope {
	case ScopeSession:
		return g.recordSessionGrant(ctx, r, subject)
	case ScopeAlways:
		return g.recordAlwaysGrant(ctx, r, subject)
	default:
		return ScopeOnce
	}
}

// recordSessionGrant keeps the accept for the rest of the conversation. A chat that never ends keeps
// none, whatever its card offered (one drawn before an update may still offer it): the accept then
// covers the one call.
func (g *Gateway) recordSessionGrant(ctx context.Context, r GrantRequest, subject grantSubject) ApprovalScope {
	if sessionScopeOff(ctx) {
		return ScopeOnce
	}
	g.approvals.GrantSession(r.ConversationID, subject, ResolvedApproval{Approved: true, OperatorID: r.OperatorID})
	return ScopeSession
}

// recordAlwaysGrant persists the operator's ScopeAlways choice and reports the scope that
// actually took effect. It degrades to what recordSessionGrant keeps when there is no store,
// no identity, or the write fails: the operator asked for the widest scope, and
// answering that with the next-widest one they can actually be given is honest, where
// reporting "always" over a failed INSERT is not.
func (g *Gateway) recordAlwaysGrant(ctx context.Context, r GrantRequest, subject grantSubject) ApprovalScope {
	var reason string
	var err error
	switch {
	case g.grants == nil:
		reason = "no durable grant store"
	case r.IdentityID == "":
		reason = "the accept carries no identity"
	default:
		if err = g.writeAlways(ctx, r.IdentityID, subject, r.Title, r.OperatorID); err == nil {
			return ScopeAlways
		}
		reason = "the durable write failed"
	}
	kept := g.recordSessionGrant(ctx, r, subject)
	slog.Warn("gateway: an 'always' accept is kept for less", "reason", reason, "kept", kept,
		"identity_id", r.IdentityID, "tool", subject.Tool, "action", subject.Action, "err", err)
	return kept
}

// writeAlways writes the durable grant and logs it. The caller has checked that there is a store.
func (g *Gateway) writeAlways(ctx context.Context, identityID string, subject grantSubject, title, operatorID string) error {
	if err := g.grants.Grant(ctx, identityID, subject.Tool, subject.Action, title, operatorID); err != nil {
		return err
	}
	slog.Info("gateway: durable approval grant recorded",
		"identity_id", identityID, "tool", subject.Tool, "action", subject.Action, "granted_by", operatorID)
	return nil
}
