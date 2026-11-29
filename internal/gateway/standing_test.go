package gateway

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
)

// The "always" a tool's own review keeps, which the gateway's tier never asks about.

const shellAction = "rm -rf build in /workspace/out #0123456789abcdef0123456789abcdef"

func standingGateway(profile config.RuntimeProfile, policy Policy) *Gateway {
	g := New(profile, &fakeStore{})
	grants := newFakeGrants()
	grants.rows[policyKey("shell_exec", shellAction)] = testIdentity
	g.SetGrantStore(grants)
	if policy != "" {
		g.SetPolicyStore(newFakePolicies(map[string]Policy{policyKey("shell_exec", ""): policy}))
	}
	return g
}

// stoppingPolicies stops the run during its lookup, which then fails for that.
type stoppingPolicies struct{ stop context.CancelFunc }

func (s stoppingPolicies) Get(ctx context.Context, _, _, _ string) (Policy, bool, error) {
	s.stop()
	return "", false, ctx.Err()
}

// A run that ended reads every policy as absent (policyFor), so nothing is offered or honoured
// on it: the absence says nothing about an ask or a deny.
func TestNothingStandsOnAStoppedRun(t *testing.T) {
	t.Parallel()
	spec, raw := tools.Spec{Name: "shell_exec", Mutating: true}, json.RawMessage(`{"command":"rm -rf build"}`)
	stopping := func() (*Gateway, context.Context) {
		ctx, cancel := context.WithCancel(identityctx.WithIdentityID(context.Background(), testIdentity))
		t.Cleanup(cancel)
		g := standingGateway(config.ProfileSingleUserHardened, "")
		g.SetPolicyStore(stoppingPolicies{stop: cancel})
		return g, ctx
	}

	g, ctx := stopping()
	if g.StandingApproval(ctx, "shell_exec", shellAction) {
		t.Fatal("an always was honoured on a run stopped during the policy read")
	}
	g, ctx = stopping()
	if options, standing := g.ToolCardOptions(ctx, spec, raw, shellAction); standing || len(options) != 1 {
		t.Fatalf("options = %+v standing=%v, want once only on a stopped run", options, standing)
	}
}

func TestStandingApproval(t *testing.T) {
	t.Parallel()
	person := identityctx.WithIdentityID(context.Background(), testIdentity)
	tests := []struct {
		name   string
		g      *Gateway
		ctx    context.Context
		action string
		want   bool
	}{
		{name: "granted, nobody in the run", g: standingGateway(config.ProfileSingleUserHardened, ""), ctx: person, action: shellAction, want: true},
		{name: "another command", g: standingGateway(config.ProfileSingleUserHardened, ""), ctx: person, action: "rm -rf docs"},
		{name: "no identity", g: standingGateway(config.ProfileSingleUserHardened, ""), ctx: context.Background(), action: shellAction},
		{name: "ask policy", g: standingGateway(config.ProfileSingleUserHardened, PolicyAsk), ctx: person, action: shellAction},
		{name: "deny policy", g: standingGateway(config.ProfileSingleUserHardened, PolicyDeny), ctx: person, action: shellAction},
		{name: "server production", g: standingGateway(config.ProfileServerProduction, ""), ctx: person, action: shellAction},
		{name: "dev", g: standingGateway(config.ProfileDev, ""), ctx: person, action: shellAction},
		{name: "no gateway", ctx: person, action: shellAction},
		{name: "empty action", g: standingGateway(config.ProfileSingleUserHardened, ""), ctx: person},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.g.StandingApproval(tt.ctx, "shell_exec", tt.action); got != tt.want {
				t.Fatalf("StandingApproval = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestToolCardOptionsOfferAlwaysOnlyWhereItCanBeKept(t *testing.T) {
	t.Parallel()
	ctx := identityctx.WithIdentityID(context.Background(), testIdentity)
	spec, raw := tools.Spec{Name: "shell_exec", Mutating: true}, json.RawMessage(`{"command":"rm -rf build"}`)

	options, standing := standingGateway(config.ProfileSingleUserHardened, "").ToolCardOptions(ctx, spec, raw, shellAction)
	if !standing || len(options) != 2 || options[0].Value != "gateway_scope:once:shell_exec" ||
		options[1].Value != "gateway_scope:always:shell_exec "+shellAction {
		t.Fatalf("options = %+v standing=%v, want once and always for this command", options, standing)
	}
	stored, err := json.Marshal(options)
	if err != nil {
		t.Fatalf("marshal options: %v", err)
	}
	if got := ScopeForAnswer(stored, options[1].Value); got != ScopeAlways {
		t.Fatalf("the always button resolves to %q", got)
	}

	for name, g := range map[string]*Gateway{
		"server production": standingGateway(config.ProfileServerProduction, ""),
		"dev":               standingGateway(config.ProfileDev, ""),
		"ask policy":        standingGateway(config.ProfileSingleUserHardened, PolicyAsk),
		"no gateway":        nil,
	} {
		if options, standing := g.ToolCardOptions(ctx, spec, raw, shellAction); standing || len(options) != 1 {
			t.Errorf("%s: options = %+v standing=%v, want once only", name, options, standing)
		}
	}
	if options, standing := standingGateway(config.ProfileSingleUserHardened, "").ToolCardOptions(ctx, spec, raw, ""); standing || len(options) != 1 {
		t.Errorf("a tool with no standing subject: options = %+v standing=%v, want once only", options, standing)
	}
}
