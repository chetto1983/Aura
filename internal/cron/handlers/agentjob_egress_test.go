package handlers

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/web"
)

// hopEngine stands for the fetcher: golang.org redirects to go.dev, which the run's consent may
// not bind. It counts the fetches the gateway let through.
type hopEngine struct{ fetches int }

func (e *hopEngine) Fetch(ctx context.Context, _, _ string) (web.Page, error) {
	e.fetches++
	c, _ := consent.FromContext(ctx)
	if !consent.DomainAllowed(c, "web_fetch", "", "go.dev") {
		return web.Page{}, consent.RefuseHost("web_fetch", "go.dev")
	}
	return web.Page{Title: "Documentation", URL: "https://go.dev/doc/"}, nil
}

// loadedWebFetch is web_fetch already loaded, so the job's one call runs without a tool_search.
type loadedWebFetch struct{ *tools.WebFetch }

func (f loadedWebFetch) Spec() tools.Spec {
	spec := f.WebFetch.Spec()
	spec.Deferred = false
	return spec
}

func runFetchJob(t *testing.T, domains []string, url string) (*hopEngine, *taskConsents, error) {
	t.Helper()
	engine := &hopEngine{}
	registry := jobRegistry()
	registry.Register(loadedWebFetch{&tools.WebFetch{Engine: engine}})
	consents := approved(consent.Subject{Tool: "web_fetch", Domains: domains})
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("f1", "web_fetch", `{"url":"`+url+`"}`)),
		agenttest.TextChunks("stop", "Fatto."),
	)
	h := AgentJobHandler{Deps: AgentDeps{Client: client, Registry: registry, Consents: consents, RunDir: t.TempDir()}}
	_, err := h.Run(context.Background(), consentJob())
	return engine, consents, err
}

func TestARefusedRedirectHopFailsTheRunNamingItsDomain(t *testing.T) {
	engine, consents, err := runFetchJob(t, []string{"golang.org"}, "https://golang.org/doc/")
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
	engine, consents, err := runFetchJob(t, []string{"golang.org"}, "https://www.example.org/")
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
	engine, consents, err := runFetchJob(t, []string{"golang.org", "go.dev"}, "https://golang.org/doc/")
	if err != nil || engine.fetches != 1 || len(consents.recorded) != 0 {
		t.Fatalf("run err = %v after %d fetches, recorded %+v; want the consented fetch to complete the run",
			err, engine.fetches, consents.recorded)
	}
}
