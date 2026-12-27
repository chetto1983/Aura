package gateway

import (
	"context"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
)

// Standing is what a person can expect of a tool before any call of it.
type Standing string

// The three answers.
const (
	StandingRuns      Standing = "runs"
	StandingAsks      Standing = "asks"
	StandingForbidden Standing = "forbidden"
)

// Standing reads what the gateway would answer to the identity on ctx, present, about the most
// careful call of spec: one with no arguments, which cannot be told from a message where only some
// calls send. It is for a page to show, never a permission: Decide reads again at every call. It
// writes and counts nothing. With no conversation, no "for this conversation" answer applies.
func (g *Gateway) Standing(ctx context.Context, spec tools.Spec) Standing {
	n := g.callNeed(WithResponder(ctx), spec, nil, ReservationKey{}, false)
	switch {
	case ctx.Err() != nil, n.kind == needApproval:
		// On a done ctx policyFor reads every policy as absent: the rules were not read.
		return StandingAsks
	case n.kind.refused():
		return StandingForbidden
	default:
		return StandingRuns
	}
}

// Allow makes spec run alone for the identity on ctx, by the "always" an approval card records, and
// returns what stands afterwards. The grant is written only where the tool's own nature is what
// asks: none for a tool that runs alone already, none against a rule or with rules that cannot be
// read, and none on a profile that reads no grant.
func (g *Gateway) Allow(ctx context.Context, spec tools.Spec) (Standing, error) {
	n := g.callNeed(WithResponder(ctx), spec, nil, ReservationKey{}, false)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if n.kind == needApproval && n.policy == "" && g != nil && g.grants != nil && GrantsApply(g.profile) {
		identityID := identityctx.IdentityID(ctx)
		if err := g.writeAlways(ctx, identityID, n.subject, spec.Title, identityID); err != nil {
			return "", err
		}
	}
	return g.Standing(ctx, spec), nil
}
