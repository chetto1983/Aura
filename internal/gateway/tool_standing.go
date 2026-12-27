package gateway

import (
	"context"

	"github.com/chetto1983/aura/internal/agent/tools"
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
