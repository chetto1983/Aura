package gateway

import (
	"context"
	"encoding/json"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
)

// standing.go is the "always" a tool's own review keeps (a destructive shell command), which
// the gateway's tier never asks about. The tool names the subject; the gateway keeps it, reads
// it and decides where it counts.

// canStand reports whether an "always" may be offered and honoured for tool: only where grants
// are recorded (RecordGrant), and never against an ask or deny policy on the tool. On a done ctx
// policyFor reads every policy as absent, so nothing stands there.
func (g *Gateway) canStand(ctx context.Context, tool string) bool {
	return g != nil && g.profile == config.ProfileSingleUserHardened &&
		g.policyFor(ctx, identityctx.IdentityID(ctx), grantSubject{Tool: tool}) == "" && ctx.Err() == nil
}

// StandingApproval reports whether the caller's identity holds an "always" for this subject.
// It holds with or without a person in the run (ADR 0041, amendment 2026-11-29).
func (g *Gateway) StandingApproval(ctx context.Context, tool, action string) bool {
	return action != "" && g.canStand(ctx, tool) &&
		g.alwaysGranted(ctx, identityctx.IdentityID(ctx), grantSubject{Tool: tool, Action: action})
}

// ToolCardOptions is the choice on a card the tool's own review parks while the gateway does
// not ask: once, which authorizes that call and nothing more (T12-C4), and, where action names a
// subject that can be kept, always. standing reports whether the second is offered.
func (g *Gateway) ToolCardOptions(ctx context.Context, spec tools.Spec, raw json.RawMessage, action string) ([]ScopeOption, bool) {
	once := scopeOptions(subjectFor(spec, raw), PolicyAsk)[0]
	if action == "" || !g.canStand(ctx, spec.Name) {
		return []ScopeOption{once}, false
	}
	subject := grantSubject{Tool: spec.Name, Action: action}
	all := scopeOptions(subject, "")
	return []ScopeOption{once, all[len(all)-1]}, true
}
