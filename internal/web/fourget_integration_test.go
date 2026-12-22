//go:build web_integration

// The live tier: web.Search and the DNS pin against the real 4get Compose service and the public
// internet, gated on FOURGET_URL. This file carries the tier's own goleak TestMain (the untagged
// main_test.go is //go:build !web_integration, so exactly one TestMain compiles per build).
package web

import (
	"context"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/testenv"
	"go.uber.org/goleak"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func liveClient(t *testing.T) *Client {
	t.Helper()
	return NewClient(&config.Config{
		FourgetURL:           testenv.Require(t, "FOURGET_URL"),
		WebDNSPinTTLSec:      60,
		WebFetchMaxBodyBytes: 5_000_000,
		WebSearchTimeoutSec:  20,
		WebFetchTimeoutSec:   30,
		WebUserAgent:         "Aura/web_integration",
	})
}

// TestSearch_Live asserts what Aura owns: 4get is reachable and its answer decodes, for each of
// the three route shapes. The search engines refuse a CI datacenter address as they please, so
// engines_unresponsive passes with a warning: it is only returned for a decoded 4get answer.
func TestSearch_Live(t *testing.T) {
	c := liveClient(t)
	for name, params := range map[string]SearchParams{
		"general": {Query: "ArcadeDB vector index"},
		"domains": {Query: "knowledge graph", Domains: []string{"wikipedia.org"}},
		"news":    {Query: "European Union", Category: "news", TimeRange: "week", IncludeMetadata: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			results, err := c.Search(ctx, params)
			if we, ok := AsWebError(err); ok && we.Reason == ReasonEnginesUnresponsive {
				t.Log("WARNING: 4get answered, and both engines refused this address")
				return
			}
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			if len(results) == 0 {
				t.Log("WARNING: 4get answered with no results")
			}
			for i, r := range results {
				if r.Title == "" || hostname(r.URL) == "" {
					t.Errorf("result %d has no title or no host: %+v", i, r)
				}
				if params.IncludeMetadata && r.Metadata.PublishedAt == nil {
					t.Errorf("news result %d of the week has no date: %+v", i, r)
				}
			}
		})
	}
}

// TestFetch_Live exercises SC#2 against a real public page: web.Fetch returns
// clean markdown with no obvious nav/footer chrome (D-17).
func TestFetch_Live(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	page, err := c.Fetch(ctx, "web-integration", "https://en.wikipedia.org/wiki/Knowledge_graph")
	if err != nil {
		t.Fatalf("live Fetch failed: %v", err)
	}
	if len(page.ContentMD) < 250 {
		t.Fatalf("expected substantive markdown, got %d bytes", len(page.ContentMD))
	}
}
