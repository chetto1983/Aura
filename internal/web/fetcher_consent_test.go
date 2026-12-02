//go:build !web_integration

package web

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chetto1983/aura/internal/consent"
)

// A scheduled run's fetch reaches only its consented domains, at every redirect hop (spec
// 2026-12-01, §A run). Each pair is two TLS servers standing for golang.org and go.dev.

// redirectPair serves golang.org, which redirects to go.dev, and go.dev, which counts its calls.
type redirectPair struct {
	client  *Client
	start   string
	landing atomic.Int32
}

func newRedirectPair(t *testing.T) *redirectPair {
	t.Helper()
	p := &redirectPair{}
	landing := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		p.landing.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(richHTML))
	}))
	t.Cleanup(landing.Close)
	_, landingPort := hostPort(t, landing.URL)
	start := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://go.dev:"+landingPort+"/doc/", http.StatusMovedPermanently)
	}))
	t.Cleanup(start.Close)
	_, startPort := hostPort(t, start.URL)

	p.client = fetchClient(t, map[string][]netip.Addr{"golang.org": {publicIP}, "go.dev": {publicIP}})
	trustTestServer(t, p.client, start)
	p.start = "https://golang.org:" + startPort + "/doc/"
	return p
}

// trustTestServer makes the hardened transport trust what srv's own client trusts. Every
// httptest TLS server shares one certificate, issued for example.com, so the handshake names it
// whatever host the URL carries.
func trustTestServer(t *testing.T, c *Client, srv *httptest.Server) {
	t.Helper()
	own := srv.Client().Transport.(*http.Transport).TLSClientConfig
	c.transport.client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{
		RootCAs: own.RootCAs, ServerName: "example.com", MinVersion: tls.VersionTLS12,
	}
}

func inRun(domains ...string) context.Context {
	return consent.WithContext(context.Background(), consent.Consent{TaskID: "task-1", RunID: "run-1",
		Subjects: []consent.Subject{{Tool: "web_fetch", Domains: domains}}})
}

func TestARedirectOffTheConsentedDomainIsRefused(t *testing.T) {
	p := newRedirectPair(t)
	_, err := p.client.Fetch(inRun("golang.org"), "conv1", p.start)
	refusal, ok := errors.AsType[*consent.DomainRefusal](err)
	if !ok || refusal.Domain != "go.dev" || refusal.Tool != "web_fetch" {
		t.Fatalf("Fetch err = %T %v, want a domain refusal naming go.dev", err, err)
	}
	if !strings.Contains(err.Error(), "`go.dev`") || strings.Contains(err.Error(), "/doc/") {
		t.Errorf("refusal %q must name go.dev and no path", err)
	}
	if n := p.landing.Load(); n != 0 {
		t.Fatalf("go.dev was called %d times, want never", n)
	}
}

func TestARedirectWithinTheConsentedDomainIsFollowed(t *testing.T) {
	p := newRedirectPair(t)
	page, err := p.client.Fetch(inRun("golang.org", "go.dev"), "conv1", p.start)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if page.Title != "The Real Title" || !strings.HasPrefix(page.URL, "https://go.dev:") || p.landing.Load() != 1 {
		t.Fatalf("page = %q at %q after %d landing calls, want the go.dev page once", page.Title, page.URL, p.landing.Load())
	}
}

func TestNoConsentOnContextFetchesAsToday(t *testing.T) {
	p := newRedirectPair(t)
	page, err := p.client.Fetch(context.Background(), "conv1", p.start)
	if err != nil || page.Title != "The Real Title" || p.landing.Load() != 1 {
		t.Fatalf("Fetch = %q, %v after %d landing calls; want the cross-domain redirect followed", page.Title, err, p.landing.Load())
	}
}

// The gateway read the URL from the arguments as a map, the tool decodes them into a struct: the
// fetcher checks the URL it is about to dial itself, so a call that read differently is refused
// before any dial. A run also never reads a page a chat cached.
func TestARunChecksTheFirstHopAndSkipsTheCache(t *testing.T) {
	p := newRedirectPair(t)
	if _, err := p.client.Fetch(context.Background(), "conv1", p.start); err != nil {
		t.Fatalf("chat Fetch: %v", err)
	}
	if _, err := p.client.Fetch(inRun("golang.org"), "conv1", p.start); err == nil {
		t.Fatal("a run read the chat's cached page, which came through go.dev")
	}
	_, err := p.client.Fetch(inRun("example.org"), "conv1", p.start)
	if refusal, ok := errors.AsType[*consent.DomainRefusal](err); !ok || refusal.Domain != "golang.org" {
		t.Fatalf("Fetch err = %v, want a domain refusal naming golang.org", err)
	}
	if n := p.landing.Load(); n != 1 {
		t.Fatalf("go.dev was called %d times, want only the chat's call", n)
	}
}

// A redirect loop inside the consent is still cut by maxRedirectHops.
func TestARedirectLoopInsideTheConsentIsStillBounded(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, r.URL.Path, http.StatusFound)
	}))
	defer srv.Close()
	_, port := hostPort(t, srv.URL)
	c := fetchClient(t, map[string][]netip.Addr{"golang.org": {publicIP}})
	trustTestServer(t, c, srv)
	_, err := c.Fetch(inRun("golang.org"), "conv1", "https://golang.org:"+port+"/loop")
	if we, ok := AsWebError(err); !ok || we.Reason != "too_many_redirects" {
		t.Fatalf("Fetch err = %v, want too_many_redirects", err)
	}
	if n := hits.Load(); n != maxRedirectHops {
		t.Fatalf("the loop dialed %d times, want %d", n, maxRedirectHops)
	}
}

// A subject declared for any site passes every hop's domain check; the SSRF guard still holds.
func TestAnAnySiteSubjectFetchesAnyDomain(t *testing.T) {
	p := newRedirectPair(t)
	page, err := p.client.Fetch(inRun(consent.AnySite), "conv1", p.start)
	if err != nil || page.Title != "The Real Title" || p.landing.Load() != 1 {
		t.Fatalf("Fetch = %q, %v after %d landing calls; want the cross-domain redirect followed", page.Title, err, p.landing.Load())
	}
	c := fetchClient(t, map[string][]netip.Addr{"metadata.test": {netip.MustParseAddr("169.254.169.254")}})
	_, err = c.Fetch(inRun(consent.AnySite), "conv1", "https://metadata.test/latest")
	if we, ok := AsWebError(err); !ok || we.Code != CodeBlockedURL {
		t.Fatalf("Fetch of a metadata host under any site = %v, want blocked_url", err)
	}
}
