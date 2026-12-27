package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
)

// What a page says of a tool before any call: Aura runs it alone, asks first, or may not use it.

const otherIdentity = "00000000-0000-0000-0000-0000000000b2"

// quietMessageSpec declares a message without the destructive mark, so only the declaration can ask.
func quietMessageSpec() tools.Spec {
	return tools.Spec{Name: "chat__post", MCPServer: "chat", Mutating: true, DeclaresMessage: true,
		RecipientFields: []string{"to"}, MessageFields: []string{"text"}, MessageUnless: []string{"draft"}}
}

func person(id string) context.Context {
	return identityctx.WithIdentityID(context.Background(), id)
}

func TestStanding(t *testing.T) {
	t.Parallel()
	const hardened, production = config.ProfileSingleUserHardened, config.ProfileServerProduction
	read, destructive := calendarReadSpec(), deleteEmailSpec()
	write := tools.Spec{Name: "mail__move_message", MCPServer: "mail", Mutating: true}
	for name, c := range map[string]struct {
		profile  config.RuntimeProfile
		spec     tools.Spec
		policy   Policy
		unread   bool
		granted  string
		noGrants bool
		want     Standing
	}{
		"a read":                                {profile: hardened, spec: read, want: StandingRuns},
		"a write":                               {profile: hardened, spec: write, want: StandingRuns},
		"a destructive tool":                    {profile: hardened, spec: destructive, want: StandingAsks},
		"a destructive mark alone":              {profile: hardened, spec: tools.Spec{Name: "x__wipe", Destructive: true}, want: StandingAsks},
		"allowed always":                        {profile: hardened, spec: destructive, granted: testIdentity, want: StandingRuns},
		"allowed always by another":             {profile: hardened, spec: destructive, granted: otherIdentity, want: StandingAsks},
		"allowed always, grants unreadable":     {profile: hardened, spec: destructive, granted: testIdentity, noGrants: true, want: StandingAsks},
		"allowed always, then asked about":      {profile: hardened, spec: destructive, granted: testIdentity, policy: PolicyAsk, want: StandingAsks},
		"a read asked about":                    {profile: hardened, spec: read, policy: PolicyAsk, want: StandingAsks},
		"a read forbidden":                      {profile: hardened, spec: read, policy: PolicyDeny, want: StandingForbidden},
		"a read, rules unreadable":              {profile: hardened, spec: read, unread: true, want: StandingAsks},
		"allowed always, rules unreadable":      {profile: hardened, spec: destructive, granted: testIdentity, unread: true, want: StandingAsks},
		"a send":                                {profile: hardened, spec: whatsAppSendSpec(), want: StandingAsks},
		"production, a read":                    {profile: production, spec: read, want: StandingRuns},
		"production, a destructive tool":        {profile: production, spec: destructive, granted: testIdentity, want: StandingForbidden},
		"production, a read forbidden":          {profile: production, spec: read, policy: PolicyDeny, want: StandingForbidden},
		"open, a destructive tool":              {profile: config.ProfileDev, spec: destructive, want: StandingRuns},
		"open, a policy, which has no effect":   {profile: config.ProfileDev, spec: read, policy: PolicyDeny, want: StandingRuns},
		"open, a send":                          {profile: config.ProfileDev, spec: whatsAppSendSpec(), want: StandingAsks},
		"open, one that sends only with some":   {profile: config.ProfileLocalTrusted, spec: quietMessageSpec(), want: StandingAsks},
		"open, a message of undeclared readers": {profile: config.ProfileDev, spec: tools.Spec{Name: "x__post", DeclaresMessage: true}, want: StandingAsks},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			g := New(c.profile, store)
			reader := sdkmetric.NewManualReader()
			provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
			g.policyDecisions = newPolicyDecisions(provider.Meter("gateway-standing-test"))
			grants := newFakeGrants()
			if c.granted != "" {
				grants.add(c.granted, c.spec.Name, "")
			}
			if c.noGrants {
				grants.hasErr = errors.New("grants down")
			}
			g.SetGrantStore(grants)
			policies := newFakePolicies(map[string]Policy{})
			if c.policy != "" {
				policies.rows[policyKey(c.spec.Name, "")] = c.policy
			}
			if c.unread {
				policies.err = errors.New("policies down")
			}
			g.SetPolicyStore(policies)

			held := len(grants.rows)
			ctx := person(testIdentity)
			// Twice: reading an answer must not change the next one.
			for range 2 {
				if got := g.Standing(ctx, c.spec); got != c.want {
					t.Fatalf("Standing = %q, want %q", got, c.want)
				}
			}
			if n := len(store.calls()) + len(store.reserves()); n != 0 {
				t.Errorf("wrote %d ledger rows, want none", n)
			}
			if len(grants.rows) != held || grants.granted != 0 {
				t.Errorf("grants went from %d to %d, %d written; want them untouched", held, len(grants.rows), grants.granted)
			}
			if n := policyDecisionCount(t, reader); n != 0 {
				t.Errorf("counted %d policy decisions, want none", n)
			}

			review, err := g.Review(WithResponder(ctx), c.spec, nil, ReservationKey{}, nil)
			if err != nil {
				t.Fatalf("Review: %v", err)
			}
			reviewed := StandingRuns
			switch {
			case review.Needed:
				reviewed = StandingAsks
			case review.Denied:
				reviewed = StandingForbidden
			}
			if reviewed != c.want {
				t.Errorf("Review of the same call says %q, the page %q", reviewed, c.want)
			}
		})
	}
}

func TestStandingWithNoGateway(t *testing.T) {
	t.Parallel()
	var absent *Gateway
	for _, c := range []struct {
		spec tools.Spec
		want Standing
	}{{deleteEmailSpec(), StandingRuns}, {whatsAppSendSpec(), StandingAsks}} {
		if got := absent.Standing(person(testIdentity), c.spec); got != c.want {
			t.Errorf("%s = %q, want %q as on an open profile", c.spec.Name, got, c.want)
		}
	}
}

// "For this conversation" is an answer to one conversation, and a page is in none.
func TestStandingIgnoresASessionAnswer(t *testing.T) {
	t.Parallel()
	g, _, ctx := approvedGateway()
	spec := deleteEmailSpec()
	g.RecordGrant(ctx, GrantRequest{ConversationID: testKey().ConversationID, IdentityID: testIdentity,
		OperatorID: testIdentity, Tool: spec.Name, Scope: ScopeSession})
	if got := g.Standing(ctx, spec); got != StandingAsks {
		t.Fatalf("Standing = %q, want %q", got, StandingAsks)
	}
}

// A policy reads as absent once the ctx is done, so a reading cut short must not say that a tool
// runs alone.
func TestStandingAsksWhenItsReadingIsCut(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(person(testIdentity))
	defer cancel()
	g := New(config.ProfileSingleUserHardened, &fakeStore{})
	g.SetPolicyStore(stoppingPolicies{stop: cancel})
	if got := g.Standing(ctx, calendarReadSpec()); got != StandingAsks {
		t.Fatalf("Standing = %q, want %q", got, StandingAsks)
	}
}

// failingAfter answers its first reads and fails the rest.
type failingAfter struct {
	mu   sync.Mutex
	left int
}

func (f *failingAfter) Get(context.Context, string, string, string) (Policy, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.left == 0 {
		return "", false, errors.New("connection lost")
	}
	f.left--
	return "", false, nil
}

func TestStandingAsksFromWhereThePoliciesFail(t *testing.T) {
	t.Parallel()
	g := New(config.ProfileSingleUserHardened, &fakeStore{})
	g.SetPolicyStore(&failingAfter{left: 1})
	for _, want := range []Standing{StandingRuns, StandingAsks, StandingAsks} {
		if got := g.Standing(person(testIdentity), calendarReadSpec()); got != want {
			t.Fatalf("Standing = %q, want %q", got, want)
		}
	}
}

// The page gives a tool its most careful answer, where a call is judged on its own arguments.
func TestStandingIsMoreCarefulThanACallThatSendsNothing(t *testing.T) {
	t.Parallel()
	g := New(config.ProfileDev, &fakeStore{})
	ctx := WithResponder(person(testIdentity))
	review, err := g.Review(ctx, quietMessageSpec(), json.RawMessage(`{"to":"anna","draft":true}`), testKey(), nil)
	if err != nil || review.Needed {
		t.Fatalf("Review of a draft = %+v, %v; want no card", review, err)
	}
	if got := g.Standing(ctx, quietMessageSpec()); got != StandingAsks {
		t.Fatalf("Standing = %q, want %q", got, StandingAsks)
	}
}
