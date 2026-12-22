//go:build !web_integration

package web

import (
	"net/url"
	"testing"
	"time"
)

func TestRoutes(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	mk := func(endpoint, engine, query string, extra ...string) route {
		v := url.Values{"s": {query}, "scraper": {engine}}
		for i := 0; i < len(extra); i += 2 {
			v.Set(extra[i], extra[i+1])
		}
		return route{endpoint: endpoint, engine: engine, params: v}
	}
	const sites = "manovra (site:ansa.it OR site:corriere.it)"
	tests := []struct {
		name string
		in   SearchParams
		want [2]route
	}{
		{
			"general, language by its first subtag",
			SearchParams{Query: "meteo Torino", Language: "it-IT"},
			[2]route{mk("web", "ddg", "meteo Torino", "country", "it-it"), mk("web", "startpage", "meteo Torino", "country", "it_IT")},
		},
		{
			"unknown language is not sent",
			SearchParams{Query: "Go generics", Language: "xx"},
			[2]route{mk("web", "ddg", "Go generics"), mk("web", "startpage", "Go generics")},
		},
		{
			"unknown period is not sent",
			SearchParams{Query: "Go generics", TimeRange: "decade"},
			[2]route{mk("web", "ddg", "Go generics"), mk("web", "startpage", "Go generics")},
		},
		{
			"quoted phrase",
			SearchParams{Query: `"hybrid search" ArcadeDB`},
			[2]route{mk("web", "startpage", `"hybrid search" ArcadeDB`), mk("web", "ddg", `"hybrid search" ArcadeDB`)},
		},
		{
			"the word email",
			SearchParams{Query: "email marketing"},
			[2]route{mk("web", "startpage", "email marketing"), mk("web", "ddg", "email marketing")},
		},
		{
			"a colon",
			SearchParams{Query: "C++ std::move"},
			[2]route{mk("web", "startpage", "C++ std::move"), mk("web", "ddg", "C++ std::move")},
		},
		{
			"an at sign",
			SearchParams{Query: "npm @types/node"},
			[2]route{mk("web", "startpage", "npm @types/node"), mk("web", "ddg", "npm @types/node")},
		},
		{
			"domains and a period",
			SearchParams{Query: "manovra", Domains: []string{"ansa.it", "Corriere.it"}, TimeRange: "week"},
			[2]route{mk("web", "startpage", sites, "time", "w"), mk("web", "ddg", sites, "newer", "2026-12-15")},
		},
		{
			"no valid domain",
			SearchParams{Query: "manovra", Domains: []string{"https://x/y"}},
			[2]route{mk("web", "ddg", "manovra"), mk("web", "startpage", "manovra")},
		},
		{
			"news of the week",
			SearchParams{Query: "manovra", Category: "news", TimeRange: "week", Language: "it"},
			[2]route{mk("news", "ddg", "manovra", "date", "w", "country", "it-it"), mk("news", "brave", "manovra", "country", "it")},
		},
		{
			"news of the year: no engine takes it",
			SearchParams{Query: "manovra", Category: "news", TimeRange: "year"},
			[2]route{mk("news", "ddg", "manovra"), mk("news", "brave", "manovra")},
		},
		{
			"news on a site is a dated web search",
			SearchParams{Query: "manovra", Category: "news", Domains: []string{"ansa.it"}, TimeRange: "day"},
			[2]route{
				mk("web", "startpage", "manovra (site:ansa.it)", "time", "d"),
				mk("web", "ddg", "manovra (site:ansa.it)", "newer", "2026-12-21"),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := routes(tt.in, now)
			for i := range got {
				if got[i].endpoint != tt.want[i].endpoint || got[i].engine != tt.want[i].engine {
					t.Errorf("route %d = %s/%s, want %s/%s", i, got[i].endpoint, got[i].engine, tt.want[i].endpoint, tt.want[i].engine)
				}
				if g, w := got[i].params.Encode(), tt.want[i].params.Encode(); g != w {
					t.Errorf("route %d params = %s, want %s", i, g, w)
				}
			}
		})
	}
}
