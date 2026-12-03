//go:build !web_integration

package web

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chetto1983/aura/internal/consent"
)

// redirectPair serves golang.org, which redirects to go.dev, and go.dev, which counts its calls.
// Both are TLS test servers.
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

// A scheduled run's consent binds destructive calls only (spec 2026-12-01, amended 2026-12-03): a
// run's fetch follows a cross-domain redirect as a chat's does, even under an empty consent.
func TestARedirectInARunIsFollowedAsInChat(t *testing.T) {
	for name, fetchCtx := range map[string]context.Context{
		"chat": t.Context(),
		"run":  consent.WithContext(t.Context(), consent.Consent{TaskID: "task-1", RunID: "run-1"}),
	} {
		p := newRedirectPair(t)
		page, err := p.client.Fetch(fetchCtx, "conv1", p.start)
		if err != nil || page.Title != "The Real Title" || !strings.HasPrefix(page.URL, "https://go.dev:") || p.landing.Load() != 1 {
			t.Fatalf("%s: Fetch = %q at %q, %v after %d landing calls; want the go.dev page once",
				name, page.Title, page.URL, err, p.landing.Load())
		}
	}
}
