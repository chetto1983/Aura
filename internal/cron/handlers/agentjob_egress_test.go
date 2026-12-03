package handlers

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/toolinvocations"
	"github.com/chetto1983/aura/internal/web"
)

// hopEngine stands for the fetcher: golang.org redirects to its host, go.dev unless set, which
// the run's consent may not bind. It counts the fetches the gateway let through.
type hopEngine struct {
	host    string
	fetches int
}

func (e *hopEngine) Fetch(ctx context.Context, _, _ string) (web.Page, error) {
	e.fetches++
	host := cmp.Or(e.host, "go.dev")
	c, _ := consent.FromContext(ctx)
	if !consent.DomainAllowed(c, "web_fetch", "", host) {
		return web.Page{}, consent.RefuseHost("web_fetch", host)
	}
	return web.Page{Title: "Documentation", URL: "https://" + host + "/doc/"}, nil
}

// loadedWebFetch is web_fetch already loaded, so the job's one call runs without a tool_search.
type loadedWebFetch struct{ *tools.WebFetch }

func (f loadedWebFetch) Spec() tools.Spec {
	spec := f.WebFetch.Spec()
	spec.Deferred = false
	return spec
}

func runFetchJob(t *testing.T, g *gateway.Gateway, domains []string, url string) (*hopEngine, *taskConsents, error) {
	t.Helper()
	engine := &hopEngine{}
	consents, err := runFetchJobOn(t, engine, g, domains, url)
	return engine, consents, err
}

func runFetchJobOn(t *testing.T, engine *hopEngine, g *gateway.Gateway, domains []string, url string) (*taskConsents, error) {
	t.Helper()
	registry := jobRegistry()
	registry.Register(loadedWebFetch{&tools.WebFetch{Engine: engine}})
	consents := approved(consent.Subject{Tool: "web_fetch", Domains: domains})
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("f1", "web_fetch", `{"url":"`+url+`"}`)),
		agenttest.TextChunks("stop", "Fatto."),
	)
	h := AgentJobHandler{Deps: AgentDeps{Client: client, Registry: registry, Gateway: g, Consents: consents, RunDir: t.TempDir()}}
	// cmd/aura's dispatch marks a scheduled run's ctx before the handler runs it.
	ctx := tools.WithScheduledRun(identityctx.WithIdentityID(context.Background(), messageOwner), consentRunID)
	_, err := h.Run(ctx, consentJob())
	return consents, err
}

// A redirect to a host with no registrable domain is refused and recorded with no domain: the
// host's words never reach the consent log as one.
func TestARefusedHopWithNoDomainIsRecordedWithNone(t *testing.T) {
	for _, host := range []string{"*", "go.dev,evil.org"} {
		consents, err := runFetchJobOn(t, &hopEngine{host: host}, nil, []string{"golang.org"}, "https://golang.org/doc/")
		if err == nil || !strings.Contains(err.Error(), "domain: web_fetch") {
			t.Fatalf("%s: run err = %v, want it failed naming the domain refusal", host, err)
		}
		if len(consents.recorded) != 1 || consents.recorded[0].Tool != "web_fetch" || consents.recorded[0].Domains != nil ||
			consents.recorded[0].Code != gateway.RefusalDomain {
			t.Fatalf("%s: recorded = %+v, want one web_fetch refusal with no domain", host, consents.recorded)
		}
	}
}

func TestARefusedRedirectHopFailsTheRunNamingItsDomain(t *testing.T) {
	engine, consents, err := runFetchJob(t, nil, []string{"golang.org"}, "https://golang.org/doc/")
	if err == nil || !strings.Contains(err.Error(), "domain: web_fetch") {
		t.Fatalf("run err = %v, want it failed naming the domain refusal", err)
	}
	if engine.fetches != 1 {
		t.Fatalf("the fetch started %d times, want once", engine.fetches)
	}
	if len(consents.recorded) != 1 || consents.recorded[0].Tool != "web_fetch" ||
		!slices.Equal(consents.recorded[0].Domains, []string{"go.dev"}) {
		t.Fatalf("recorded = %+v, want one web_fetch refusal naming go.dev", consents.recorded)
	}
}

func TestAFetchOutsideTheConsentIsRecordedByItsDomain(t *testing.T) {
	engine, consents, err := runFetchJob(t, nil, []string{"golang.org"}, "https://www.example.org/")
	if err == nil || !strings.Contains(err.Error(), "domain: web_fetch") {
		t.Fatalf("run err = %v, want it failed naming the domain refusal", err)
	}
	if engine.fetches != 0 {
		t.Fatalf("the refused fetch started %d times", engine.fetches)
	}
	if len(consents.recorded) != 1 || !slices.Equal(consents.recorded[0].Domains, []string{"example.org"}) {
		t.Fatalf("recorded = %+v, want one refusal naming example.org", consents.recorded)
	}
}

func TestAFetchInsideTheConsentCompletesTheRun(t *testing.T) {
	engine, consents, err := runFetchJob(t, nil, []string{"golang.org", "go.dev"}, "https://golang.org/doc/")
	if err != nil || engine.fetches != 1 || len(consents.recorded) != 0 {
		t.Fatalf("run err = %v after %d fetches, recorded %+v; want the consented fetch to complete the run",
			err, engine.fetches, consents.recorded)
	}
}

// A hop refusal is recorded on the real ledger's terms: one `end` row per key (ON CONFLICT DO
// NOTHING), and under a strict profile the gateway writes it for the unobserved run. That one row
// is the refusal's deny fact.
func TestAHopRefusalRecordsOneDomainDenyFact(t *testing.T) {
	store := &ledgerStore{}
	_, _, err := runFetchJob(t, gateway.New(config.ProfileSingleUserHardened, store), []string{"golang.org"}, "https://golang.org/doc/")
	if err == nil || !strings.Contains(err.Error(), "domain: web_fetch") {
		t.Fatalf("run err = %v, want it failed naming the domain refusal", err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	var ends []toolinvocations.Event
	for _, row := range store.rows {
		if row.ToolName == "web_fetch" && row.Event == toolinvocations.EventEnd {
			ends = append(ends, row)
		}
	}
	if len(ends) != 1 {
		t.Fatalf("web_fetch end rows = %+v, want exactly one", ends)
	}
	meta := ends[0].Meta
	if meta["gateway_verdict"] != "deny" || meta["reason"] != gateway.RefusalDomain || meta["scheduled_run_id"] != consentRunID {
		t.Fatalf("the end row's meta = %v, want the domain deny fact of this run", meta)
	}
}

// The same refused hop on the wiring a scheduled run has in cmd/aura: web_fetch is deferred and
// unwrapped, so its first call is answered by the dispatch gate and the model calls it again; the
// job's agent has no background executor (newAgentWorker sets none), so the call runs inline. The
// model then tries go.dev itself, which the gateway refuses before it runs. Each call keeps its
// own single `end` row: the hop's carries the deny fact, beside the pre-call refusal's.
func TestAHopRefusalOnTheScheduledRunWiringKeepsItsDenyFact(t *testing.T) {
	store := &ledgerStore{}
	registry := jobRegistry()
	registry.Register(&tools.WebFetch{Engine: &hopEngine{}})
	consents := approved(consent.Subject{Tool: "web_fetch", Domains: []string{"golang.org"}})
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("f0", "web_fetch", `{"url":"https://golang.org/"}`)),
		agenttest.ToolCallTurn(agenttest.MakeToolCall("f1", "web_fetch", `{"url":"https://golang.org/"}`)),
		agenttest.ToolCallTurn(agenttest.MakeToolCall("f2", "web_fetch", `{"url":"https://go.dev/"}`)),
		agenttest.TextChunks("stop", "Non ho potuto leggere go.dev."),
	)
	h := AgentJobHandler{Deps: AgentDeps{Client: client, Registry: registry, Consents: consents, RunDir: t.TempDir(),
		Gateway: gateway.New(config.ProfileSingleUserHardened, store)}}
	ctx := tools.WithScheduledRun(identityctx.WithIdentityID(context.Background(), messageOwner), consentRunID)
	if _, err := h.Run(ctx, consentJob()); err == nil || !strings.Contains(err.Error(), "domain: web_fetch") {
		t.Fatalf("run err = %v, want it failed naming the domain refusals", err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	ends := map[string][]toolinvocations.Event{}
	for _, row := range store.rows {
		if row.Event == toolinvocations.EventEnd {
			ends[row.ToolCallID] = append(ends[row.ToolCallID], row)
		}
	}
	for _, id := range []string{"f1", "f2"} {
		if len(ends[id]) != 1 {
			t.Fatalf("%s end rows = %+v, want exactly one", id, ends[id])
		}
		if meta := ends[id][0].Meta; meta["gateway_verdict"] != "deny" || meta["reason"] != gateway.RefusalDomain {
			t.Errorf("%s end row meta = %v, want the domain deny fact", id, meta)
		}
	}
	if meta := ends["f1"][0].Meta; meta["unobserved"] != true || meta["scheduled_run_id"] != consentRunID {
		t.Errorf("the hop's end row meta = %v, want it closing the run's reservation", meta)
	}
	if len(ends["f0"]) != 0 {
		t.Errorf("the gated first call wrote end rows %+v", ends["f0"])
	}
}
