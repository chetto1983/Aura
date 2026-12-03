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

// A scheduled agent_job's run carries its consent, and the consent binds its destructive calls
// only (spec 2026-12-01, §A run, amended 2026-12-03).

func consentRun(subjects ...consent.Subject) context.Context {
	return WithTaskConsent(headlessContext(), consent.Consent{TaskID: "task-1", RunID: "run-1", Subjects: subjects})
}

// calendarReadSpec is the PIM's get_calendar_events as the bridge mounts it: a read.
func calendarReadSpec() tools.Spec {
	return tools.Spec{Name: "calendar__get_calendar_events", MCPServer: "calendar",
		TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: "get_calendar_events"}
}

// deleteEmailSpec is the PIM's delete_email as the bridge mounts it: destructive.
func deleteEmailSpec() tools.Spec {
	return tools.Spec{Name: "calendar__delete_email", MCPServer: "calendar", Mutating: true, Destructive: true,
		TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: "delete_email"}
}

var allProfiles = []config.RuntimeProfile{config.ProfileDev, config.ProfileLocalTrusted, config.ProfileSingleUserHardened}

// The 2026-12-03 VM case: a run was refused a read of the operator's own calendar. A call whose
// tier is not Destructive is not held to the consent, on any profile: an empty consent lets it run
// with no deny fact and no refusal.
func TestANonDestructiveCallRunsOutsideTheConsent(t *testing.T) {
	t.Parallel()
	calls := []struct {
		spec tools.Spec
		args string
	}{
		{tools.Spec{Name: "web_fetch"}, `{"url":"https://example.org/any/page"}`},
		{calendarReadSpec(), `{}`},
		{tools.Spec{Name: "memory__memory_upsert_fact", MCPServer: "memory", Mutating: true,
			TrustedRecipeSource: "recipe:memory", TrustedRecipeTool: "memory_upsert_fact"}, `{"subject":"operator","fact":"likes tea"}`},
		{ordinaryWriteSpec(), `{"command":"curl https://example.org"}`},
		{tools.Spec{Name: "tool_search"}, `{"query":"mail"}`},
		// Multiplexed with no action field: its goals-only call is read, and graded Normal.
		{tools.Spec{Name: "swarm_spawn", Mutating: true, Multiplexed: true}, `{"goals":["summarise the inbox"]}`},
		{tools.Spec{Name: "mail_watch", Mutating: true, Multiplexed: true}, `{"action":"status"}`},
	}
	for _, profile := range allProfiles {
		for _, c := range calls {
			store := &fakeStore{}
			v, err := New(profile, store).Decide(consentRun(), c.spec, json.RawMessage(c.args), testKey())
			if err != nil || v.Decision != Allow || v.Refusal || v.Scope == ScopeConsent {
				t.Errorf("%s %s = %+v, %v; want allowed as with no consent", profile, c.spec.Name, v, err)
			}
			for _, fact := range store.calls() {
				if fact.Meta["gateway_verdict"] == string(Deny) {
					t.Errorf("%s %s wrote a deny fact %+v", profile, c.spec.Name, fact)
				}
			}
		}
	}
}

func TestADestructiveCallOutsideTheConsentIsRefused(t *testing.T) {
	t.Parallel()
	listed := consentRun(consent.Subject{Tool: "skill_manage", Action: "delete"})
	for _, profile := range allProfiles {
		t.Run(string(profile), func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			g := New(profile, store)
			v, err := g.Decide(listed, deleteEmailSpec(), json.RawMessage(`{"id":"m1"}`), testKey())
			if err != nil {
				t.Fatalf("Decide: %v", err)
			}
			if v.Decision != Deny || !v.Refusal || v.RefusalCode != RefusalOutsideConsent {
				t.Fatalf("verdict = %+v, want an outside_consent refusal", v)
			}
			if !strings.Contains(v.Reason, "calendar__delete_email") || !strings.Contains(v.Reason, "do not retry") {
				t.Errorf("reason %q must name the subject and say not to retry", v.Reason)
			}
			assertDenyFactReason(t, store, RefusalOutsideConsent)
			if n := len(store.reserves()); n != 0 {
				t.Fatalf("%d reservations on a refused call", n)
			}

			inside, err := g.Decide(listed, gatedSpec(), obsoleteSkillArgs, testKey())
			if err != nil || inside.Decision != Allow {
				t.Fatalf("listed skill_manage delete = %+v, %v; want allowed", inside, err)
			}
		})
	}
}

// A nil gateway is today's Allow no-op, but not for a run's consent: the refusal stands.
func TestANilGatewayStillRefusesOutsideTheConsent(t *testing.T) {
	t.Parallel()
	var g *Gateway
	v, err := g.Decide(consentRun(), deleteEmailSpec(), json.RawMessage(`{}`), testKey())
	if err != nil || v.Decision != Deny || v.RefusalCode != RefusalOutsideConsent {
		t.Fatalf("nil gateway = %+v, %v; want an outside_consent refusal", v, err)
	}
}

// A multiplexed tool's subject is its action, and its action decides whether the consent binds it:
// listing one destructive action allows that action only, a read of the same tool is free, and a
// call whose arguments cannot be read is held to the consent and is not the listed one.
func TestAMultiplexedSubjectIsItsAction(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consent.Subject{Tool: "mail_watch", Action: "disable"})
	spec := tools.Spec{Name: "mail_watch", Mutating: true, Multiplexed: true}
	g := New(config.ProfileSingleUserHardened, &fakeStore{})
	for args, want := range map[string]Decision{
		`{"action":"disable"}`:     Allow,
		`{"action":"remove_rule"}`: Deny,
		`{"action":"status"}`:      Allow,
		`{"action":`:               Deny,
		`{"action":7}`:             Deny,
	} {
		v, err := g.Decide(ctx, spec, json.RawMessage(args), testKey())
		if err != nil || v.Decision != want {
			t.Errorf("mail_watch %s = %+v, %v; want %s", args, v, err, want)
		}
	}
}

// The card's schedule-time tier is the run's: every subject DeclaredBound keeps, a run's call of
// it is held to the consent, and every subject it drops, a run's call of it is not. The task's
// schedule, whose tier its arguments decide, is kept without them: fail closed.
func TestDeclaredBoundAgreesWithTheRun(t *testing.T) {
	t.Parallel()
	pimSend := tools.Spec{Name: "calendar__send_email", MCPServer: "calendar", Mutating: true, Destructive: true,
		TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: "send_email"}
	forget := tools.Spec{Name: "memory__memory_forget", MCPServer: "memory", Mutating: true, Destructive: true,
		TrustedRecipeSource: "recipe:memory", TrustedRecipeTool: "memory_forget"}
	skill := tools.Spec{Name: "skill_manage", Mutating: true, Multiplexed: true}
	board := tools.Spec{Name: "board", Mutating: true, Multiplexed: true}
	swarm := tools.Spec{Name: "swarm_spawn", Mutating: true, Multiplexed: true}
	task := tools.Spec{Name: "task", Mutating: true, Multiplexed: true}
	for _, c := range []struct {
		spec      tools.Spec
		action    string
		runArgs   string
		want      bool
		runAgrees bool
	}{
		{tools.Spec{Name: "web_fetch"}, "", `{"url":"https://example.org/"}`, false, true},
		{calendarReadSpec(), "", `{"calendarId":"primary"}`, false, true},
		{ordinaryWriteSpec(), "", `{"command":"rm -rf /workspace/tmp"}`, false, true},
		{pimSend, "", `{"to":["a@x.it"],"subject":"s","body":"b"}`, true, true},
		{deleteEmailSpec(), "", `{"id":"m1"}`, true, true},
		{forget, "", `{"subject":"operator"}`, true, true},
		{skill, "delete", `{"action":"delete","name":"old"}`, true, true},
		{skill, "create", `{"action":"create","name":"new"}`, false, true},
		{board, "delete", `{"action":"delete","id":"c1"}`, true, true},
		{board, "add", `{"action":"add","title":"t"}`, false, true},
		{swarm, "", `{"goals":["g"]}`, false, true},
		{task, "cancel", `{"action":"cancel","task_id":"t1"}`, false, true},
		// Kept with no arguments to grade; a run's plain reminder is not destructive.
		{task, "schedule", `{"action":"schedule","kind":"reminder","payload":{"text":"hi"}}`, true, false},
	} {
		if got := DeclaredBound(c.spec, c.action); got != c.want {
			t.Errorf("DeclaredBound(%s, %q) = %v, want %v", c.spec.Name, c.action, got, c.want)
		}
		if run := boundByConsent(c.spec, json.RawMessage(c.runArgs)); (run == c.want) != c.runAgrees {
			t.Errorf("%s %q: a run's call is bound %v, DeclaredBound %v", c.spec.Name, c.action, run, c.want)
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

// skillDeletePolicy holds one policy on the listed destructive subject, skill_manage delete.
func skillDeletePolicy(policy Policy) func(*Gateway) {
	return func(g *Gateway) {
		g.SetPolicyStore(newFakePolicies(map[string]Policy{policyKey("skill_manage", "delete"): policy}))
	}
}

func TestADenyPolicyStillWinsOverTheConsent(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consent.Subject{Tool: "skill_manage", Action: "delete"})
	v, store := unattended(t, ctx, skillDeletePolicy(PolicyDeny), gatedSpec(), obsoleteSkillArgs)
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
	inRun := func(subjects ...consent.Subject) context.Context {
		return tools.WithScheduledRun(consentRun(subjects...), "run-7")
	}
	for name, tc := range map[string]struct {
		ctx    context.Context
		spec   tools.Spec
		args   json.RawMessage
		reason string
		runID  string
	}{
		"consent refusal in a run":     {inRun(), deleteEmailSpec(), json.RawMessage(`{}`), RefusalOutsideConsent, "run-7"},
		"policy refusal in a run":      {inRun(), ordinaryWriteSpec(), shell, RefusalPolicy, "run-7"},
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
	ctx := consentRun(consent.Subject{Tool: "skill_manage", Action: "delete"})
	v, store := unattended(t, ctx, skillDeletePolicy(PolicyAsk), gatedSpec(), obsoleteSkillArgs)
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
	ctx := consentRun(consent.Subject{Tool: "skill_manage", Action: "delete"})
	if _, err := g.Decide(ctx, gatedSpec(), obsoleteSkillArgs, testKey()); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Decide(ctx, calendarReadSpec(), json.RawMessage(`{}`), testKey()); err != nil {
		t.Fatal(err)
	}
	if got := consentRefusalCount(t, reader, RefusalOutsideConsent); got != 0 {
		t.Fatalf("allowed calls counted %d refusals", got)
	}
	if _, err := g.Decide(ctx, deleteEmailSpec(), json.RawMessage(`{}`), testKey()); err != nil {
		t.Fatal(err)
	}
	if got := consentRefusalCount(t, reader, RefusalOutsideConsent); got != 1 {
		t.Fatalf("one refusal counted %d times under outside_consent", got)
	}
}
