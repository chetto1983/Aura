package gateway

import (
	"context"
	"errors"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
)

// "On her own" on a connector's page: the "always" of an approval card, given before any card.

func TestAllow(t *testing.T) {
	t.Parallel()
	const hardened = config.ProfileSingleUserHardened
	read, destructive := calendarReadSpec(), deleteEmailSpec()
	destructive.Title = "Delete a message"
	for name, c := range map[string]struct {
		profile config.RuntimeProfile
		spec    tools.Spec
		policy  Policy
		unread  bool
		want    Standing
		granted int
	}{
		"a tool that asks by nature":        {profile: hardened, spec: destructive, want: StandingRuns, granted: 1},
		"a send":                            {profile: hardened, spec: whatsAppSendSpec(), want: StandingRuns, granted: 1},
		"a tool that runs alone by nature":  {profile: hardened, spec: read, want: StandingRuns},
		"a rule that asks":                  {profile: hardened, spec: destructive, policy: PolicyAsk, want: StandingAsks},
		"a rule that asks about a read":     {profile: hardened, spec: read, policy: PolicyAsk, want: StandingAsks},
		"a rule that forbids":               {profile: hardened, spec: destructive, policy: PolicyDeny, want: StandingForbidden},
		"rules that cannot be read":         {profile: hardened, spec: destructive, unread: true, want: StandingAsks},
		"production refuses it anyway":      {profile: config.ProfileServerProduction, spec: destructive, want: StandingForbidden},
		"open, a send is asked every time":  {profile: config.ProfileDev, spec: whatsAppSendSpec(), want: StandingAsks},
		"open, the rest runs without grant": {profile: config.ProfileLocalTrusted, spec: destructive, want: StandingRuns},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g, grants := New(c.profile, &fakeStore{}), newFakeGrants()
			g.SetGrantStore(grants)
			policies := newFakePolicies(map[string]Policy{})
			if c.policy != "" {
				policies.rows[policyKey(c.spec.Name, "")] = c.policy
			}
			if c.unread {
				policies.err = errors.New("policies down")
			}
			g.SetPolicyStore(policies)

			got, err := g.Allow(person(testIdentity), c.spec)
			if err != nil || got != c.want {
				t.Fatalf("Allow = %q, %v; want %q", got, err, c.want)
			}
			if grants.granted != c.granted {
				t.Fatalf("%d grants written, want %d", grants.granted, c.granted)
			}
			if c.granted == 0 {
				return
			}
			if by := grants.rows[grantKey(testIdentity, c.spec.Name, "")]; by != testIdentity || grants.title != c.spec.Title {
				t.Errorf("grant by %q titled %q, want the person's own titled %q", by, grants.title, c.spec.Title)
			}
			if other := g.Standing(person(otherIdentity), c.spec); other != StandingAsks {
				t.Errorf("another person's answer became %q", other)
			}
		})
	}
}

func TestAllowSaysThatTheGrantFailed(t *testing.T) {
	t.Parallel()
	g, grants := New(config.ProfileSingleUserHardened, &fakeStore{}), newFakeGrants()
	grants.grantErr = errors.New("grants down")
	g.SetGrantStore(grants)
	if got, err := g.Allow(person(testIdentity), deleteEmailSpec()); err == nil {
		t.Fatalf("Allow = %q with a failed write, want an error", got)
	}
	if got := g.Standing(person(testIdentity), deleteEmailSpec()); got != StandingAsks {
		t.Fatalf("Standing = %q after a failed write, want %q", got, StandingAsks)
	}
}

// A done ctx reads every policy as absent, so it cannot tell a tool's nature from a rule.
func TestAllowOnADoneContextGrantsNothing(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(person(testIdentity))
	defer cancel()
	g, grants := New(config.ProfileSingleUserHardened, &fakeStore{}), newFakeGrants()
	g.SetGrantStore(grants)
	g.SetPolicyStore(stoppingPolicies{stop: cancel})
	if got, err := g.Allow(ctx, deleteEmailSpec()); !errors.Is(err, context.Canceled) || grants.granted != 0 {
		t.Fatalf("Allow = %q, %v with %d grants; want the cancellation and none", got, err, grants.granted)
	}
}

func TestAllowWithNothingToKeepIt(t *testing.T) {
	t.Parallel()
	var absent *Gateway
	if got, err := absent.Allow(person(testIdentity), whatsAppSendSpec()); got != StandingAsks || err != nil {
		t.Errorf("no gateway: Allow = %q, %v; want %q", got, err, StandingAsks)
	}
	bare := New(config.ProfileSingleUserHardened, &fakeStore{})
	if got, err := bare.Allow(person(testIdentity), deleteEmailSpec()); got != StandingAsks || err != nil {
		t.Errorf("no grant store: Allow = %q, %v; want %q", got, err, StandingAsks)
	}
}
