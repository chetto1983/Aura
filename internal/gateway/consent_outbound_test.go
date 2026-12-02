package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/consent"
)

// A consented outbound call reaches only the recipients its task's card showed (spec 2026-12-01,
// §A run, step 2).

// pimSendSpec is the PIM's send_email as the bridge mounts it: mutating, not marked destructive.
func pimSendSpec() tools.Spec {
	return tools.Spec{Name: "calendar__send_email", MCPServer: "calendar", Mutating: true,
		TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: "send_email"}
}

func whatsAppFileSpec() tools.Spec {
	return tools.Spec{Name: "whatsapp__send_file", MCPServer: "whatsapp", Mutating: true, Destructive: true,
		TrustedRecipeSource: "recipe:whatsapp", TrustedRecipeTool: "send_file"}
}

func mailTo(to ...string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"to": to, "subject": "Riepilogo", "body": "ok"})
	return raw
}

// consentedSend is a send_email subject the operator approved for one recipient.
func consentedSend() consent.Subject {
	return consent.Subject{Tool: "calendar__send_email", Recipients: []string{"davide@example.com"}}
}

func TestAConsentedSendSkipsTheDraftClaim(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consentedSend())
	send := mailTo("Davide@Example.COM", "davide@example.com")
	for _, profile := range allProfiles {
		v, err := New(profile, &fakeStore{}).Decide(ctx, pimSendSpec(), send, testKey())
		if err != nil || v.Decision != Allow {
			t.Errorf("%s: consented send = %+v, %v; want allowed with no reviewed draft", profile, v, err)
		}
	}
	v, store := unattended(t, ctx, nil, pimSendSpec(), send)
	if v.Decision != Allow || v.Scope != ScopeConsent {
		t.Fatalf("verdict = %+v, want allowed by the consent", v)
	}
	reserves := store.reserves()
	if len(reserves) != 1 || reserves[0].Meta["approval_scope"] != "consent" || reserves[0].Meta["gateway_tier"] != "destructive" {
		t.Fatalf("reservations = %+v, want one reviewed-send reservation: destructive, approval_scope consent", reserves)
	}
	if facts := store.calls(); len(facts) != 0 {
		t.Fatalf("deny facts = %+v, want none", facts)
	}
}

// The draft's own validation still holds a consented send: a field no draft accepts, such as a
// bcc, could reach someone the consent never named.
// Nobody can review a run's send, so its refusal names the field and tells the run to stop.
func TestAConsentedSendWithAFieldNoDraftAcceptsIsRefused(t *testing.T) {
	t.Parallel()
	whatsApp := tools.Spec{Name: "whatsapp__send_message", MCPServer: "whatsapp", Mutating: true,
		TrustedRecipeSource: "recipe:whatsapp", TrustedRecipeTool: "send_message"}
	for name, tc := range map[string]struct {
		subject consent.Subject
		spec    tools.Spec
		args    string
		field   string
	}{
		"email with a bcc": {consentedSend(), pimSendSpec(),
			`{"to":["davide@example.com"],"bcc":["x@example.com"],"subject":"s","body":"b"}`, `"bcc"`},
		"email with an unknown body format": {consentedSend(), pimSendSpec(),
			`{"to":["davide@example.com"],"subject":"s","body":"b","bodyFormat":"rtf"}`, `"bodyFormat"`},
		"whatsapp to a spaced number": {consent.Subject{Tool: "whatsapp__send_message", Recipients: []string{"393331234567"}}, whatsApp,
			`{"recipient":"+39 333 1234567","message":"hi"}`, `"recipient"`},
	} {
		ctx := consentRun(tc.subject)
		for _, profile := range allProfiles {
			v, err := New(profile, &fakeStore{}).Decide(ctx, tc.spec, json.RawMessage(tc.args), testKey())
			if err != nil || v.Decision != Deny || v.RefusalCode != RefusalMessageReview {
				t.Fatalf("%s, %s: verdict = %+v, %v; want the message review's refusal", name, profile, v, err)
			}
			if !strings.Contains(v.Reason, tc.field) || !strings.Contains(v.Reason, "do not retry") ||
				strings.Contains(v.Reason, "review required") {
				t.Errorf("%s, %s: reason %q must name %s, say not to retry and ask for no review", name, profile, v.Reason, tc.field)
			}
		}
	}
	v, _ := unattended(t, headlessContext(), nil, whatsApp, json.RawMessage(`{"recipient":"+39 333 1234567","message":"hi"}`))
	if v.RefusalCode != RefusalMessageReview || !strings.Contains(v.Reason, "message review required") || !strings.Contains(v.Reason, `"recipient"`) {
		t.Errorf("outside a run: reason %q, want the review's wording naming the field", v.Reason)
	}
}

func TestASendToAnotherRecipientIsRefusedNamingIt(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consentedSend())
	for _, profile := range allProfiles {
		store := &fakeStore{}
		v, err := New(profile, store).Decide(ctx, pimSendSpec(), mailTo("davide@example.com", "Other@Example.com"), testKey())
		if err != nil || v.Decision != Deny || !v.Refusal || v.RefusalCode != RefusalRecipient {
			t.Fatalf("%s: verdict = %+v, %v; want a recipient refusal", profile, v, err)
		}
		if !strings.Contains(v.Reason, "other@example.com") || strings.Contains(v.Reason, "davide@example.com") ||
			!strings.Contains(v.Reason, "do not retry") {
			t.Errorf("%s: reason %q must name only the recipient outside the consent and say not to retry", profile, v.Reason)
		}
		assertDenyFactReason(t, store, RefusalRecipient)
		if n := len(store.reserves()); n != 0 {
			t.Fatalf("%s: %d reservations on a refused send", profile, n)
		}
	}
}

// Fail closed: a send the check cannot read, a send to nobody, and a subject bound to nobody all
// refuse; none falls through to the draft path or an allow.
func TestASendTheConsentCannotCheckIsRefused(t *testing.T) {
	t.Parallel()
	bound := consentRun(consentedSend())
	unbound := consentRun(consent.Subject{Tool: "calendar__send_email"})
	for name, args := range map[string]string{
		"no to":                    `{"subject":"s","body":"b"}`,
		"empty to":                 `{"to":[],"subject":"s","body":"b"}`,
		"to not a list of strings": `{"to":42,"subject":"s","body":"b"}`,
		"arguments not an object":  `["davide@example.com"]`,
	} {
		v, err := New(config.ProfileDev, &fakeStore{}).Decide(bound, pimSendSpec(), json.RawMessage(args), testKey())
		if err != nil || v.Decision != Deny || v.RefusalCode != RefusalRecipient {
			t.Errorf("%s: verdict = %+v, %v; want a recipient refusal", name, v, err)
		}
	}
	v, err := New(config.ProfileDev, &fakeStore{}).Decide(unbound, pimSendSpec(), mailTo("davide@example.com"), testKey())
	if err != nil || v.Decision != Deny || v.RefusalCode != RefusalRecipient {
		t.Errorf("a subject bound to nobody = %+v, %v; want a recipient refusal", v, err)
	}
}

func TestACalendarInviteIsBoundToItsAttendees(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consent.Subject{Tool: "calendar__create_event", Recipients: []string{"b@example.com"}})
	for args, want := range map[string]string{
		`{"title":"x","attendees":["B@Example.com"]}`: "",
		`{"title":"x"}`: "",
		`{"title":"x","attendees":["b@example.com","c@example.com"]}`: RefusalRecipient,
		`{"title":"x","attendees":"c@example.com"}`:                   RefusalRecipient,
		`{"title":"x","attendees":[7]}`:                               RefusalRecipient,
	} {
		v, store := unattended(t, ctx, nil, createEventSpec(), json.RawMessage(args))
		switch {
		case want == "" && (v.Decision != Allow || v.Scope != ScopeConsent || len(store.reserves()) != 1):
			t.Errorf("invite %s = %+v, want allowed by the consent and reserved once", args, v)
		case want != "" && (v.Decision != Deny || v.RefusalCode != want):
			t.Errorf("invite %s = %+v, want a %s refusal", args, v, want)
		case want != "" && strings.Contains(args, "c@example.com") && !strings.Contains(v.Reason, "c@example.com"):
			t.Errorf("invite %s: reason %q must name c@example.com", args, v.Reason)
		}
	}
	unbound := consentRun(consent.Subject{Tool: "calendar__create_event"})
	if v, _ := unattended(t, unbound, nil, createEventSpec(), json.RawMessage(`{"title":"x","attendees":["b@example.com"]}`)); v.RefusalCode != RefusalRecipient {
		t.Errorf("an invite whose consent binds no attendee = %+v, want a recipient refusal", v)
	}
}

// A consented outbound call that no draft reviews, whatever its tier, runs with no card.
func TestAConsentedDestructiveSendWithNoDraftRuns(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consent.Subject{Tool: "whatsapp__send_file", Recipients: []string{"393331234567"}})
	v, store := unattended(t, ctx, nil, whatsAppFileSpec(), json.RawMessage(`{"recipient":"+39 333 1234567","media_path":"/workspace/a.pdf"}`))
	if v.Decision != Allow || v.Scope != ScopeConsent || len(store.reserves()) != 1 {
		t.Fatalf("consented send_file = %+v, want allowed by the consent and reserved once", v)
	}
}

func TestAPolicyStillHoldsAConsentedSend(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consentedSend())
	for policy, code := range map[Policy]string{PolicyDeny: RefusalPolicy, PolicyAsk: RefusalNoApprover} {
		policies := newFakePolicies(map[string]Policy{policyKey("calendar__send_email", ""): policy})
		v, store := unattended(t, ctx, func(g *Gateway) { g.SetPolicyStore(policies) }, pimSendSpec(), mailTo("davide@example.com"))
		if v.Decision != Deny || v.RefusalCode != code || len(store.reserves()) != 0 {
			t.Errorf("%s policy = %+v, want a %s refusal and no reservation", policy, v, code)
		}
	}
}

func TestARecipientRefusalIsCountedByReason(t *testing.T) {
	t.Parallel()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = provider.Shutdown(t.Context()) })

	g := New(config.ProfileDev, &fakeStore{})
	g.consentRefusals = newConsentRefusals(provider.Meter("gateway-recipient-metric-test"))
	ctx := consentRun(consentedSend())
	if _, err := g.Decide(ctx, pimSendSpec(), mailTo("davide@example.com"), testKey()); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Decide(ctx, pimSendSpec(), mailTo("other@example.com"), testKey()); err != nil {
		t.Fatal(err)
	}
	if got := consentRefusalCount(t, reader, RefusalRecipient); got != 1 {
		t.Fatalf("one recipient refusal counted %d times under recipient", got)
	}
	if got := consentRefusalCount(t, reader, RefusalOutsideConsent); got != 0 {
		t.Fatalf("a recipient refusal counted %d times under outside_consent", got)
	}
}

func TestOutsideConsentNamesWhoTheRunWasRefused(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consentedSend())
	recipientsOf := func(ctx context.Context, spec tools.Spec, raw json.RawMessage) []string {
		t.Helper()
		recipients, domains := OutsideConsent(ctx, spec, raw)
		if domains != nil {
			t.Errorf("a send's domains = %v, want nil", domains)
		}
		return recipients
	}
	if got := recipientsOf(ctx, pimSendSpec(), mailTo("davide@example.com", "x@example.com")); len(got) != 1 || got[0] != "x@example.com" {
		t.Errorf("listed send = %v, want [x@example.com]", got)
	}
	unlisted := tools.Spec{Name: "whatsapp__send_message", MCPServer: "whatsapp", Mutating: true,
		TrustedRecipeSource: "recipe:whatsapp", TrustedRecipeTool: "send_message"}
	if got := recipientsOf(ctx, unlisted, json.RawMessage(`{"recipient":"+39 333 1234567","message":"hi"}`)); len(got) != 1 || got[0] != "393331234567" {
		t.Errorf("unlisted send = %v, want every recipient it names", got)
	}
	if got := recipientsOf(headlessContext(), pimSendSpec(), mailTo("x@example.com")); got != nil {
		t.Errorf("no consent on ctx = %v, want nil", got)
	}
	if got := recipientsOf(ctx, pimSendSpec(), json.RawMessage(`{"to":42}`)); got != nil {
		t.Errorf("unreadable send = %v, want nil", got)
	}
}
