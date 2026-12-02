package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// A run's URL tool reaches only the domains its task's card showed (spec 2026-12-01, §A run).

func webFetchSpec() tools.Spec { return tools.Spec{Name: "web_fetch"} }

func fetchURL(u string) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"url": u})
	return raw
}

func consentedFetch(domains ...string) consent.Subject {
	return consent.Subject{Tool: "web_fetch", Domains: domains}
}

func TestAWebFetchToAnotherDomainIsRefused(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consentedFetch("go.dev"))
	for _, profile := range allProfiles {
		store := &fakeStore{}
		v, err := New(profile, store).Decide(ctx, webFetchSpec(), fetchURL("https://example.org/"), testKey())
		if err != nil || v.Decision != Deny || !v.Refusal || v.RefusalCode != RefusalDomain {
			t.Fatalf("%s: verdict = %+v, %v; want a domain refusal", profile, v, err)
		}
		if !strings.Contains(v.Reason, "`example.org`") || !strings.Contains(v.Reason, "do not retry") {
			t.Errorf("%s: reason %q must name example.org and say not to retry", profile, v.Reason)
		}
		assertDenyFactReason(t, store, RefusalDomain)
	}
	for _, u := range []string{"https://go.dev/blog/", "https://blog.go.dev/", "https://GO.DEV./doc"} {
		if v, _ := unattended(t, ctx, nil, webFetchSpec(), fetchURL(u)); v.Decision != Allow || v.Refusal {
			t.Errorf("fetch %s = %+v, want allowed by the consent", u, v)
		}
	}
	if got := DomainsOutsideConsent(ctx, webFetchSpec(), fetchURL("https://www.example.org/x")); len(got) != 1 || got[0] != "example.org" {
		t.Errorf("DomainsOutsideConsent = %v, want [example.org]", got)
	}
	if got := RecipientsOutsideConsent(ctx, webFetchSpec(), fetchURL("https://example.org/")); got != nil {
		t.Errorf("RecipientsOutsideConsent of a fetch = %v, want nil", got)
	}
	if !IsConsentRefusal(RefusalDomain) {
		t.Error("a domain refusal is not recorded as a refusal against the consent")
	}
}

// Fail closed: a URL the check cannot read, a host with no registrable domain, and a subject
// bound to no domain all refuse as `domain`; none is allowed.
func TestAnUnreadableURLIsRefusedInARun(t *testing.T) {
	t.Parallel()
	bound := consentRun(consentedFetch("go.dev"))
	for name, args := range map[string]string{
		"does not parse":          `{"url":"https://go.dev/%zz"}`,
		"no host":                 `{"url":"https:///doc"}`,
		"not a web scheme":        `{"url":"ftp://go.dev/"}`,
		"no url":                  `{}`,
		"url not a string":        `{"url":42}`,
		"arguments not an object": `["https://go.dev/"]`,
		"host is a public suffix": `{"url":"https://dev/"}`,
		"host with a comma":       `{"url":"https://go.dev,example.org/"}`,
	} {
		v, err := New(config.ProfileDev, &fakeStore{}).Decide(bound, webFetchSpec(), json.RawMessage(args), testKey())
		if err != nil || v.Decision != Deny || v.RefusalCode != RefusalDomain {
			t.Errorf("%s: verdict = %+v, %v; want a domain refusal", name, v, err)
		}
	}
	unbound := consentRun(consentedFetch())
	if v, _ := unattended(t, unbound, nil, webFetchSpec(), fetchURL("https://go.dev/")); v.Decision != Deny || v.RefusalCode != RefusalDomain {
		t.Errorf("a subject bound to no domain = %+v, want a domain refusal", v)
	}
	ip := consentRun(consentedFetch("go.dev"))
	if v, _ := unattended(t, ip, nil, webFetchSpec(), fetchURL("https://93.184.216.34/")); v.RefusalCode != RefusalDomain {
		t.Errorf("an IP-literal host = %+v, want a domain refusal", v)
	}
}

func TestADomainRefusalIsCountedByReason(t *testing.T) {
	t.Parallel()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = provider.Shutdown(t.Context()) })

	g := New(config.ProfileDev, &fakeStore{})
	g.consentRefusals = newConsentRefusals(provider.Meter("gateway-domain-metric-test"))
	ctx := consentRun(consentedFetch("go.dev"))
	for _, u := range []string{"https://go.dev/", "https://example.org/"} {
		if _, err := g.Decide(ctx, webFetchSpec(), fetchURL(u), testKey()); err != nil {
			t.Fatal(err)
		}
	}
	if got := consentRefusalCount(t, reader, RefusalDomain); got != 1 {
		t.Fatalf("one domain refusal counted %d times under domain", got)
	}
}

func TestAnAnySiteCallPassesTheDomainCheck(t *testing.T) {
	t.Parallel()
	ctx := consentRun(consentedFetch(consent.AnySite))
	for _, u := range []string{"https://example.org/", "https://news.ansa.it/x", "https://93.184.216.34/"} {
		if v, _ := unattended(t, ctx, nil, webFetchSpec(), fetchURL(u)); v.Decision != Allow || v.Refusal {
			t.Errorf("fetch %s under any site = %+v, want allowed", u, v)
		}
	}
	if v, _ := unattended(t, ctx, nil, webFetchSpec(), fetchURL("https:///no-host")); v.RefusalCode != RefusalDomain {
		t.Errorf("an unreadable URL under any site = %+v, want a domain refusal", v)
	}
	mixed := consentRun(consentedFetch(consent.AnySite, "go.dev"))
	if v, _ := unattended(t, mixed, nil, webFetchSpec(), fetchURL("https://example.org/")); v.RefusalCode != RefusalDomain {
		t.Errorf("* beside a named domain = %+v, want it read as no wildcard and refused", v)
	}
}

// A hop refusal reaches the gateway only at FinishCall: the call was allowed. Its one `end` row
// is its deny fact, on a strict profile beside the unobserved markers and on a dev one alone, and
// it is counted once.
func TestAHopRefusalIsCountedOnceUnderDomain(t *testing.T) {
	t.Parallel()
	for _, profile := range []config.RuntimeProfile{config.ProfileSingleUserHardened, config.ProfileDev} {
		reader := sdkmetric.NewManualReader()
		provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
		t.Cleanup(func() { _ = provider.Shutdown(t.Context()) })

		store := &fakeStore{}
		g := New(profile, store)
		g.consentRefusals = newConsentRefusals(provider.Meter("gateway-hop-metric-test"))
		ctx := tools.WithScheduledRun(tools.WithUnobservedDispatch(consentRun(consentedFetch("golang.org"))), "run-1")
		ctx = WithReservationKey(ctx, testKey(), webFetchSpec(), fetchURL("https://golang.org/doc/"), time.Now())
		refusal := consent.RefuseHost("web_fetch", "go.dev")
		g.FinishCall(ctx, tools.ToolResult{}, fmt.Errorf("web_fetch: %w", refusal))

		if got := consentRefusalCount(t, reader, RefusalDomain); got != 1 {
			t.Fatalf("%s: one hop refusal counted %d times under domain", profile, got)
		}
		rows := store.calls()
		if len(rows) != 1 || rows[0].Event != toolinvocations.EventEnd || rows[0].ToolCallID != testKey().ToolCallID ||
			rows[0].Status != "error" || !strings.Contains(rows[0].Error, refusal.Error()) {
			t.Fatalf("%s: rows = %+v, want one end row carrying the refusal", profile, rows)
		}
		meta := rows[0].Meta
		if meta["gateway_verdict"] != "deny" || meta["reason"] != RefusalDomain || meta["gateway_tier"] == nil ||
			meta["unobserved"] != true || meta["scheduled_run_id"] != "run-1" {
			t.Fatalf("%s: end row meta = %v, want the deny fact's markers beside the run's", profile, meta)
		}
	}
	var none *Gateway
	none.FinishCall(t.Context(), tools.ToolResult{}, consent.RefuseHost("web_fetch", "go.dev"))
}
