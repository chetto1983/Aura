package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/obs"
)

// A scheduled agent_job's run carries its consent (spec 2026-12-01, §A run).

func consentRun(subjects ...consent.Subject) context.Context {
	return WithTaskConsent(headlessContext(), consent.Consent{TaskID: "task-1", RunID: "run-1", Subjects: subjects})
}

func calendarListSpec() tools.Spec {
	return tools.Spec{Name: "calendar__list_events", MCPServer: "calendar",
		TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: "list_events"}
}

func createEventSpec() tools.Spec {
	return tools.Spec{Name: "calendar__create_event", MCPServer: "calendar", Mutating: true,
		TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: "create_event"}
}

func sendEmailSpec() tools.Spec {
	return tools.Spec{Name: "calendar__send_email", MCPServer: "calendar", Mutating: true, Destructive: true,
		TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: "send_email"}
}

var allProfiles = []config.RuntimeProfile{config.ProfileDev, config.ProfileLocalTrusted, config.ProfileSingleUserHardened}

func TestTheConsentHoldsOnEveryProfile(t *testing.T) {
	t.Parallel()
	listed := consentRun(consent.Subject{Tool: "read_file"})
	for _, profile := range allProfiles {
		t.Run(string(profile), func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			g := New(profile, store)
			v, err := g.Decide(listed, calendarListSpec(), json.RawMessage(`{}`), testKey())
			if err != nil {
				t.Fatalf("Decide: %v", err)
			}
			if v.Decision != Deny || !v.Refusal || v.RefusalCode != RefusalOutsideConsent {
				t.Fatalf("verdict = %+v, want an outside_consent refusal", v)
			}
			if !strings.Contains(v.Reason, "calendar__list_events") || !strings.Contains(v.Reason, "do not retry") {
				t.Errorf("reason %q must name the subject and say not to retry", v.Reason)
			}
			assertDenyFactReason(t, store, RefusalOutsideConsent)
			if n := len(store.reserves()); n != 0 {
				t.Fatalf("%d reservations on a refused call", n)
			}

			inside, err := g.Decide(listed, readOnlySpec(), json.RawMessage(`{"path":"a.md"}`), testKey())
			if err != nil || inside.Decision != Allow {
				t.Fatalf("listed read_file = %+v, %v; want allowed", inside, err)
			}
		})
	}
}

// A nil gateway is today's Allow no-op, but not for a run's consent: the refusal stands.
func TestANilGatewayStillRefusesOutsideTheConsent(t *testing.T) {
	t.Parallel()
	var g *Gateway
	v, err := g.Decide(consentRun(), readOnlySpec(), json.RawMessage(`{}`), testKey())
	if err != nil || v.Decision != Deny || v.RefusalCode != RefusalOutsideConsent {
		t.Fatalf("nil gateway = %+v, %v; want an outside_consent refusal", v, err)
	}
}

func TestAnEmptyConsentRefusesEverythingButToolSearch(t *testing.T) {
	t.Parallel()
	calls := []struct {
		spec tools.Spec
		args string
	}{
		{readOnlySpec(), `{"path":"a.md"}`},
		{ordinaryWriteSpec(), `{"command":"ls"}`},
		// An event is outbound, but a subject outside the consent is refused before any outbound
		// rule: an unlisted invite never falls through to today's Allow.
		{createEventSpec(), `{"title":"x"}`},
		{sendEmailSpec(), `{"to":"a@example.com"}`},
		{tools.Spec{Name: "task", Mutating: true, Multiplexed: true}, `{"action":"list"}`},
	}
	for _, profile := range allProfiles {
		for _, c := range calls {
			g := New(profile, &fakeStore{})
			v, err := g.Decide(consentRun(), c.spec, json.RawMessage(c.args), testKey())
			if err != nil || v.Decision != Deny || v.RefusalCode != RefusalOutsideConsent {
				t.Errorf("%s %s = %+v, %v; want an outside_consent refusal", profile, c.spec.Name, v, err)
			}
		}
		g := New(profile, &fakeStore{})
		v, err := g.Decide(consentRun(), tools.Spec{Name: "tool_search"}, json.RawMessage(`{"query":"mail"}`), testKey())
		if err != nil || v.Decision != Allow {
			t.Errorf("%s tool_search = %+v, %v; want allowed", profile, v, err)
		}
	}
}

// A multiplexed tool's subject is its action: listing one action allows that action only, and a
// call whose action cannot be read is not the listed one.
func TestAMultiplexedSubjectIsItsAction(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consent.Subject{Tool: "task", Action: "list"})
	spec := tools.Spec{Name: "task", Mutating: true, Multiplexed: true}
	g := New(config.ProfileSingleUserHardened, &fakeStore{})
	for args, want := range map[string]Decision{
		`{"action":"list"}`:   Allow,
		`{"action":"cancel"}`: Deny,
		`{"action":`:          Deny,
		`{}`:                  Deny,
	} {
		v, err := g.Decide(ctx, spec, json.RawMessage(args), testKey())
		if err != nil || v.Decision != want {
			t.Errorf("task %s = %+v, %v; want %s", args, v, err, want)
		}
	}
}

func TestAListedDestructiveSubjectRunsWithoutACard(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consent.Subject{Tool: "skill_manage", Action: "delete"})
	v, store := unattended(t, ctx, nil, gatedSpec(), obsoleteSkillArgs)
	if v.Decision != Allow || v.Scope != ScopeConsent {
		t.Fatalf("verdict = %+v, want allowed by the consent", v)
	}
	reserves := store.reserves()
	if len(reserves) != 1 || reserves[0].Meta["approval_scope"] != "consent" {
		t.Fatalf("reservations = %+v, want one recorded with approval_scope consent", reserves)
	}

	g := New(config.ProfileSingleUserHardened, &fakeStore{})
	review, err := g.Review(WithResponder(ctx), gatedSpec(), obsoleteSkillArgs, testKey(), nil)
	if err != nil || review.Needed {
		t.Fatalf("Review = %+v, %v; a consented call needs no card", review, err)
	}
}

func TestADenyPolicyStillWinsOverTheConsent(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consent.Subject{Tool: "shell_exec"})
	policies := newFakePolicies(map[string]Policy{policyKey("shell_exec", ""): PolicyDeny})
	v, store := unattended(t, ctx, func(g *Gateway) { g.SetPolicyStore(policies) },
		ordinaryWriteSpec(), json.RawMessage(`{"command":"ls"}`))
	if v.Decision != Deny || !v.Refusal || v.RefusalCode != RefusalPolicy {
		t.Fatalf("verdict = %+v, want the policy's refusal", v)
	}
	assertDenyFactReason(t, store, "policy")
}

// Every deny fact a scheduled run writes names the run, as the run's other ledger rows do, whatever
// refused the call; outside a run none does.
func TestADenyFactNamesItsScheduledRun(t *testing.T) {
	t.Parallel()
	denyShell := func(g *Gateway) {
		g.SetPolicyStore(newFakePolicies(map[string]Policy{policyKey("shell_exec", ""): PolicyDeny}))
	}
	shell := json.RawMessage(`{"command":"ls"}`)
	inRun := func(subject consent.Subject) context.Context {
		return tools.WithScheduledRun(consentRun(subject), "run-7")
	}
	for name, tc := range map[string]struct {
		ctx    context.Context
		spec   tools.Spec
		args   json.RawMessage
		reason string
		runID  string
	}{
		"consent refusal in a run":     {inRun(consent.Subject{Tool: "read_file"}), calendarListSpec(), json.RawMessage(`{}`), RefusalOutsideConsent, "run-7"},
		"policy refusal in a run":      {inRun(consent.Subject{Tool: "shell_exec"}), ordinaryWriteSpec(), shell, RefusalPolicy, "run-7"},
		"policy refusal outside a run": {headlessContext(), ordinaryWriteSpec(), shell, RefusalPolicy, ""},
	} {
		v, store := unattended(t, tc.ctx, denyShell, tc.spec, tc.args)
		if v.Decision != Deny || v.RefusalCode != tc.reason {
			t.Fatalf("%s: verdict = %+v, want a %s refusal", name, v, tc.reason)
		}
		assertDenyFactReason(t, store, tc.reason)
		runID, stamped := store.calls()[0].Meta["scheduled_run_id"]
		if tc.runID == "" && stamped {
			t.Errorf("%s: deny fact names run %v outside a run", name, runID)
		}
		if tc.runID != "" && runID != tc.runID {
			t.Errorf("%s: deny fact names run %v, want %s", name, runID, tc.runID)
		}
	}
}

// An ask policy is the operator asking to be asked for every call: a consent does not answer it,
// as an "always" grant does not.
func TestAnAskPolicyIsNotAnsweredByTheConsent(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consent.Subject{Tool: "shell_exec"})
	policies := newFakePolicies(map[string]Policy{policyKey("shell_exec", ""): PolicyAsk})
	v, store := unattended(t, ctx, func(g *Gateway) { g.SetPolicyStore(policies) },
		ordinaryWriteSpec(), json.RawMessage(`{"command":"ls"}`))
	assertDenied(t, v, store)
}

func TestNoConsentOnContextKeepsTodaysPath(t *testing.T) {
	t.Parallel()
	g, store, ctx := approvedGateway()
	review, err := g.Review(ctx, gatedSpec(), obsoleteSkillArgs, testKey(), nil)
	if err != nil || !review.Needed {
		t.Fatalf("Review = %+v, %v; a chat's gated call parks as before", review, err)
	}
	v, err := g.Decide(ctx, readOnlySpec(), json.RawMessage(`{"path":"a.md"}`), testKey())
	if err != nil || v.Decision != Allow {
		t.Fatalf("a chat's read = %+v, %v; want allowed", v, err)
	}
	for _, fact := range store.calls() {
		if fact.Meta["reason"] == RefusalOutsideConsent {
			t.Fatalf("a chat with no consent wrote a consent refusal: %+v", fact)
		}
	}
}

func consentRefusalCount(t *testing.T, reader *sdkmetric.ManualReader, reason string) int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect: %v", err)
	}
	name := obs.MustDescriptor(obs.SchedulerConsentRefusalsID).Name
	var total int64
	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if m.Name != name || !ok {
				continue
			}
			for _, p := range sum.DataPoints {
				if v, _ := p.Attributes.Value(attribute.Key(obs.AttributeOutcome)); v.AsString() == reason {
					total += p.Value
				}
			}
		}
	}
	return total
}

func TestAConsentRefusalIsCountedByReason(t *testing.T) {
	t.Parallel()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })

	g := New(config.ProfileDev, &fakeStore{})
	g.consentRefusals = newConsentRefusals(provider.Meter("gateway-consent-metric-test"))
	ctx := consentRun(consent.Subject{Tool: "read_file"})
	if _, err := g.Decide(ctx, readOnlySpec(), json.RawMessage(`{}`), testKey()); err != nil {
		t.Fatal(err)
	}
	if got := consentRefusalCount(t, reader, RefusalOutsideConsent); got != 0 {
		t.Fatalf("an allowed call counted %d refusals", got)
	}
	if _, err := g.Decide(ctx, calendarListSpec(), json.RawMessage(`{}`), testKey()); err != nil {
		t.Fatal(err)
	}
	if got := consentRefusalCount(t, reader, RefusalOutsideConsent); got != 1 {
		t.Fatalf("one refusal counted %d times under outside_consent", got)
	}
}
