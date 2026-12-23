package gateway

import (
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

// whatsAppSendSpec is WhatsApp's send_message as the bridge mounts it, with what its server declares.
func whatsAppSendSpec() tools.Spec {
	return tools.Spec{Name: "whatsapp__send_message", MCPServer: "whatsapp", Mutating: true, Destructive: true,
		TrustedRecipeSource: "recipe:whatsapp", TrustedRecipeTool: "send_message",
		RecipientFields: []string{"recipient"}, DeclaresMessage: true, MessageFields: []string{"message"},
		Parameters: json.RawMessage(`{"type":"object","required":["recipient","message"]}`)}
}

func whatsAppTo(recipient string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"recipient": recipient, "message": "ok"})
	return raw
}

func whatsAppFileSpec() tools.Spec {
	return tools.Spec{Name: "whatsapp__send_file", MCPServer: "whatsapp", Mutating: true, Destructive: true,
		TrustedRecipeSource: "recipe:whatsapp", TrustedRecipeTool: "send_file",
		RecipientFields: []string{"recipient"}, DeclaresMessage: true, MessageFields: []string{},
		Parameters: json.RawMessage(`{"type":"object","required":["recipient","media_path"]}`)}
}

func mailTo(to ...string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"to": to, "subject": "Riepilogo", "body": "ok"})
	return raw
}

// consentedSend is a WhatsApp send the operator approved for one recipient.
func consentedSend() consent.Subject {
	return consent.Subject{Tool: "whatsapp__send_message", Recipients: []string{"393331234567"}}
}

func TestAConsentedSendSkipsTheDraftClaim(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consentedSend())
	send := whatsAppTo("393331234567@s.whatsapp.net")
	for _, profile := range allProfiles {
		v, err := New(profile, &fakeStore{}).Decide(ctx, whatsAppSendSpec(), send, testKey())
		if err != nil || v.Decision != Allow {
			t.Errorf("%s: consented send = %+v, %v; want allowed with no reviewed draft", profile, v, err)
		}
	}
	v, store := unattended(t, ctx, nil, whatsAppSendSpec(), send)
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

// The draft's own validation still holds a consented send: a field no draft accepts could reach
// someone, or send something, the consent never named.
// Nobody can review a run's send, so its refusal names the field and tells the run to stop.
func TestAConsentedSendWithAFieldNoDraftAcceptsIsRefused(t *testing.T) {
	t.Parallel()
	whatsApp := whatsAppSendSpec()
	for name, tc := range map[string]struct {
		args  string
		field string
	}{
		"a field the draft does not accept": {`{"recipient":"393331234567","message":"hi","media_path":"/workspace/a.pdf"}`, `"media_path"`},
		"a spaced number":                   {`{"recipient":"+39 333 1234567","message":"hi"}`, `"recipient"`},
	} {
		ctx := consentRun(consentedSend())
		for _, profile := range allProfiles {
			v, err := New(profile, &fakeStore{}).Decide(ctx, whatsApp, json.RawMessage(tc.args), testKey())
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

func TestASendToAnUnlistedRecipientIsStillRefused(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consent.Subject{Tool: "mail__send_message", Recipients: []string{"davide@example.com"}})
	for _, profile := range allProfiles {
		store := &fakeStore{}
		v, err := New(profile, store).Decide(ctx, goferSpec("send_message", "to", "cc", "bcc"), mailTo("davide@example.com", "Other@Example.com"), testKey())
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
	unbound := consentRun(consent.Subject{Tool: "whatsapp__send_message"})
	for name, args := range map[string]string{
		"no recipient":            `{"message":"m"}`,
		"empty recipient":         `{"recipient":[],"message":"m"}`,
		"recipient not a string":  `{"recipient":42,"message":"m"}`,
		"arguments not an object": `["393331234567"]`,
	} {
		v, err := New(config.ProfileDev, &fakeStore{}).Decide(bound, whatsAppSendSpec(), json.RawMessage(args), testKey())
		if err != nil || v.Decision != Deny || v.RefusalCode != RefusalRecipient {
			t.Errorf("%s: verdict = %+v, %v; want a recipient refusal", name, v, err)
		}
	}
	v, err := New(config.ProfileDev, &fakeStore{}).Decide(unbound, whatsAppSendSpec(), whatsAppTo("393331234567"), testKey())
	if err != nil || v.Decision != Deny || v.RefusalCode != RefusalRecipient {
		t.Errorf("a subject bound to nobody = %+v, %v; want a recipient refusal", v, err)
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
		policies := newFakePolicies(map[string]Policy{policyKey("whatsapp__send_message", ""): policy})
		v, store := unattended(t, ctx, func(g *Gateway) { g.SetPolicyStore(policies) }, whatsAppSendSpec(), whatsAppTo("393331234567"))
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
	if _, err := g.Decide(ctx, whatsAppSendSpec(), whatsAppTo("393331234567"), testKey()); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Decide(ctx, whatsAppSendSpec(), whatsAppTo("393337654321"), testKey()); err != nil {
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
	mailSend := goferSpec("send_message", "to", "cc", "bcc")
	ctx := consentRun(consent.Subject{Tool: "mail__send_message", Recipients: []string{"davide@example.com"}})
	recipientsOf := OutsideConsent
	if got := recipientsOf(ctx, mailSend, mailTo("davide@example.com", "x@example.com")); len(got) != 1 || got[0] != "x@example.com" {
		t.Errorf("listed send = %v, want [x@example.com]", got)
	}
	if got := recipientsOf(ctx, whatsAppSendSpec(), json.RawMessage(`{"recipient":"+39 333 1234567","message":"hi"}`)); len(got) != 1 || got[0] != "393331234567" {
		t.Errorf("unlisted send = %v, want every recipient it names", got)
	}
	if got := recipientsOf(headlessContext(), mailSend, mailTo("x@example.com")); got != nil {
		t.Errorf("no consent on ctx = %v, want nil", got)
	}
	if got := recipientsOf(ctx, mailSend, json.RawMessage(`{"to":42}`)); got != nil {
		t.Errorf("unreadable send = %v, want nil", got)
	}
}

// goferSpec is a Gofer (recipe:mail) tool as the bridge mounts it: Destructive by its sends
// annotation, with the recipient fields its _meta declares (spec 2026-12-03-gofer-send-recipients).
func goferSpec(tool string, fields ...string) tools.Spec {
	return tools.Spec{Name: "mail__" + tool, MCPServer: "mail", Mutating: true, Destructive: true,
		TrustedRecipeSource: "recipe:mail", TrustedRecipeTool: tool, RecipientFields: fields}
}

// A declared tool's call is checked against the recipients its own fields name, read through
// ConsentTarget: a bound send runs, an unbound recipient is refused, and a call that names nobody
// in its declared fields runs, since its server refuses one that would email someone unnamed.
func TestAConsentHoldsADeclaredSendToItsDeclaredRecipients(t *testing.T) {
	t.Parallel()
	send, deleteEvent := goferSpec("send_message", "to", "cc", "bcc"), goferSpec("delete_event", "recipients")
	ctx := consentRun(consent.Subject{Tool: "mail__send_message", Recipients: []string{"ann@x.it"}},
		consent.Subject{Tool: "mail__delete_event"})
	for name, tc := range map[string]struct {
		spec tools.Spec
		args string
	}{
		"a bound send":             {send, `{"to":["Ann <ANN@x.it>"],"subject":"s","body":"b"}`},
		"a call that names nobody": {deleteEvent, `{"event_id":"e1"}`},
		"an empty declared field":  {deleteEvent, `{"event_id":"e1","recipients":[]}`},
	} {
		if v, store := unattended(t, ctx, nil, tc.spec, json.RawMessage(tc.args)); v.Decision != Allow || v.Scope != ScopeConsent || len(store.reserves()) != 1 {
			t.Errorf("%s: verdict = %+v, want allowed by the consent and reserved once", name, v)
		}
	}
	for name, tc := range map[string]struct {
		spec          tools.Spec
		args, outside string
	}{
		"a bcc outside the card":            {send, `{"to":["ann@x.it"],"bcc":"m@evil.example","subject":"s","body":"b"}`, "m@evil.example"},
		"a guest on a card bound to nobody": {deleteEvent, `{"event_id":"e1","recipients":["Guest <g@x.it>"]}`, "g@x.it"},
	} {
		v, store := unattended(t, ctx, nil, tc.spec, json.RawMessage(tc.args))
		if v.Decision != Deny || v.RefusalCode != RefusalRecipient || !strings.Contains(v.Reason, tc.outside) || len(store.reserves()) != 0 {
			t.Errorf("%s: verdict = %+v, want a recipient refusal naming %s", name, v, tc.outside)
		}
	}
}

// A card's recipients keep binding a send whose tool no longer declares its fields (final review
// m1, 2026-12-04): the run refuses it as a recipient refusal and says why; a subject that binds
// nobody still runs.
func TestAConsentRefusesARecipientTheToolNoLongerDeclares(t *testing.T) {
	t.Parallel()
	send := goferSpec("send_message")
	args := json.RawMessage(`{"to":["evil@y.it"],"subject":"s","body":"b"}`)
	bound := consentRun(consent.Subject{Tool: "mail__send_message", Recipients: []string{"ann@x.it"}})
	v, store := unattended(t, bound, nil, send, args)
	if v.Decision != Deny || v.RefusalCode != RefusalRecipient || !strings.Contains(v.Reason, "no longer names its recipients") || len(store.reserves()) != 0 {
		t.Errorf("a bound card on an undeclared send: verdict = %+v, want a recipient refusal", v)
	}
	unbound := consentRun(consent.Subject{Tool: "mail__send_message"})
	if v, store := unattended(t, unbound, nil, send, args); v.Decision != Allow || v.Scope != ScopeConsent || len(store.reserves()) != 1 {
		t.Errorf("a card bound to nobody on an undeclared send: verdict = %+v, want allowed by the consent", v)
	}
}
