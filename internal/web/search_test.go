//go:build !web_integration

package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/config"
)

// fake4get answers per engine, the way 4get does: always 200, with the outcome in `status`.
type fake4get struct {
	mu      sync.Mutex
	calls   []string // engine of each request, in order
	engines map[string]http.HandlerFunc
}

func (f *fake4get) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	engine := r.URL.Query().Get("scraper")
	f.mu.Lock()
	f.calls = append(f.calls, engine)
	f.mu.Unlock()
	f.engines[engine](w, r)
}

func (f *fake4get) asked() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, ",")
}

const captcha = "DuckDuckGo returned an image captcha"

func failing(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": status})
	}
}

// hit is one 4get result; date is Unix seconds or nil.
func hit(url string, date any) map[string]any {
	return map[string]any{"title": "T " + url, "description": "D", "url": url, "date": date, "thumb": map[string]any{"url": nil, "ratio": nil}}
}

func answering(npt any, hits ...map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if hits == nil {
			hits = []map[string]any{}
		}
		kind := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "npt": npt, kind: hits})
	}
}

func searchClient(t *testing.T, engines map[string]http.HandlerFunc) (*Client, *fake4get) {
	t.Helper()
	f := &fake4get{engines: engines}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return testClient(t, srv.URL), f
}

func testClient(t *testing.T, fourgetURL string) *Client {
	t.Helper()
	return NewClient(&config.Config{
		FourgetURL:           fourgetURL,
		WebDNSPinTTLSec:      60,
		WebFetchMaxBodyBytes: 5_000_000,
		WebSearchTimeoutSec:  20,
		WebFetchTimeoutSec:   30,
		WebUserAgent:         "Aura/test web",
	})
}

func urlsOf(results []Result) string {
	urls := make([]string, len(results))
	for i, r := range results {
		urls[i] = r.URL
	}
	return strings.Join(urls, " ")
}

func mustSearch(t *testing.T, c *Client, p SearchParams) []Result {
	t.Helper()
	res, err := c.Search(context.Background(), p)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	return res
}

func TestSearch_MapsResults(t *testing.T) {
	c, _ := searchClient(t, map[string]http.HandlerFunc{"ddg": answering("ddg22.rd8F", hit("https://a.it/1", 1797673440))})

	lean := mustSearch(t, c, SearchParams{Query: "q"})
	if len(lean) != 1 || lean[0].Title != "T https://a.it/1" || lean[0].Snippet != "D" || lean[0].Metadata != nil {
		t.Fatalf("lean result = %+v", lean)
	}
	full := mustSearch(t, c, SearchParams{Query: "q", IncludeMetadata: true})
	m := full[0].Metadata
	if m == nil || m.Engine != "duckduckgo" || m.Category != "general" || m.PublishedAt == nil || *m.PublishedAt != "2026-12-19T09:44:00Z" {
		t.Fatalf("metadata = %+v", m)
	}
}

func TestSearch_SendsTheConfiguredUserAgent(t *testing.T) {
	var ua string
	c, _ := searchClient(t, map[string]http.HandlerFunc{"ddg": func(w http.ResponseWriter, r *http.Request) {
		ua = r.UserAgent()
		answering(nil)(w, r)
	}})
	mustSearch(t, c, SearchParams{Query: "q"})
	if ua != "Aura/test web" {
		t.Errorf("User-Agent = %q", ua)
	}
}

func TestSearch_DropsResultsWithNoHost(t *testing.T) {
	c, _ := searchClient(t, map[string]http.HandlerFunc{
		"ddg": answering(nil, hit("f", nil), hit("http:///go/v1/x", nil), hit("https://a.it/1", nil)),
	})
	if got := urlsOf(mustSearch(t, c, SearchParams{Query: "q"})); got != "https://a.it/1" {
		t.Errorf("urls = %q", got)
	}
}

func TestSearch_MaxResults(t *testing.T) {
	c, _ := searchClient(t, map[string]http.HandlerFunc{
		"ddg": answering(nil, hit("https://a.it/1", nil), hit("https://a.it/2", nil), hit("https://a.it/3", nil)),
	})
	if got := urlsOf(mustSearch(t, c, SearchParams{Query: "q", MaxResults: 2})); got != "https://a.it/1 https://a.it/2" {
		t.Errorf("urls = %q", got)
	}
}

func TestSearch_FallsBackWhenAnEngineFails(t *testing.T) {
	c, f := searchClient(t, map[string]http.HandlerFunc{
		"ddg": failing(captcha), "startpage": answering("startpage2.x", hit("https://s.it/1", nil)),
	})
	res := mustSearch(t, c, SearchParams{Query: "q", IncludeMetadata: true})
	if urlsOf(res) != "https://s.it/1" || res[0].Metadata.Engine != "startpage" || f.asked() != "ddg,startpage" {
		t.Errorf("urls %q, asked %q", urlsOf(res), f.asked())
	}
}

// 4get answers an engine name it does not know with its first one, in silence. The page token
// names the engine that answered.
func TestSearch_FallsBackWhenAnotherEngineAnswered(t *testing.T) {
	c, f := searchClient(t, map[string]http.HandlerFunc{
		"ddg":       answering("startpage2.x", hit("https://wrong.it/1", nil)),
		"startpage": answering("startpage3.x", hit("https://s.it/1", nil)),
	})
	if got := urlsOf(mustSearch(t, c, SearchParams{Query: "q"})); got != "https://s.it/1" || f.asked() != "ddg,startpage" {
		t.Errorf("urls %q, asked %q", got, f.asked())
	}
}

func TestSearch_NoResultsIsAnAnswer(t *testing.T) {
	c, f := searchClient(t, map[string]http.HandlerFunc{"ddg": answering(nil)})
	if res := mustSearch(t, c, SearchParams{Query: "q"}); res == nil || len(res) != 0 || f.asked() != "ddg" {
		t.Errorf("results %v, asked %q", res, f.asked())
	}
}

func TestSearch_BothEnginesFail(t *testing.T) {
	c, f := searchClient(t, map[string]http.HandlerFunc{"ddg": failing(captcha), "startpage": failing("Startpage returned a captcha")})
	for range 2 {
		_, err := c.Search(context.Background(), SearchParams{Query: "q"})
		assertWebErr(t, err, CodeSearchUnavailable, ReasonEnginesUnresponsive)
		if we, _ := AsWebError(err); strings.Contains(strings.ToLower(we.Message), "captcha") {
			t.Errorf("4get's own words reached the model: %q", we.Message)
		}
	}
	if f.asked() != "ddg,startpage,ddg,startpage" {
		t.Errorf("a failure was cached: asked %q", f.asked())
	}
}

func TestSearch_Unreachable(t *testing.T) {
	broken := map[string]http.HandlerFunc{
		"a 502":     func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"not JSON":  func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
		"no status": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) },
	}
	for name, h := range broken {
		t.Run(name, func(t *testing.T) {
			c, _ := searchClient(t, map[string]http.HandlerFunc{"ddg": h, "startpage": h})
			_, err := c.Search(context.Background(), SearchParams{Query: "q"})
			assertWebErr(t, err, CodeSearchUnavailable, ReasonSearchUnreachable)
		})
	}
	t.Run("nothing listens", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		srv.Close()
		_, err := testClient(t, srv.URL).Search(context.Background(), SearchParams{Query: "q"})
		assertWebErr(t, err, CodeSearchUnavailable, ReasonSearchUnreachable)
	})
}

func TestSearch_NotConfigured(t *testing.T) {
	_, err := testClient(t, "").Search(context.Background(), SearchParams{Query: "q"})
	assertWebErr(t, err, CodeSearchUnavailable, ReasonSearchNotConfigured)
}

func TestSearch_UnknownCategory(t *testing.T) {
	c, f := searchClient(t, nil)
	_, err := c.Search(context.Background(), SearchParams{Query: "q", Category: "images"})
	assertWebErr(t, err, CodeSearchUnavailable, "unsupported_category")
	if f.asked() != "" {
		t.Errorf("asked %q", f.asked())
	}
}

func hangs(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

func TestSearch_SlowFirstEngineLeavesTimeForTheSecond(t *testing.T) {
	c, _ := searchClient(t, map[string]http.HandlerFunc{"ddg": hangs, "startpage": answering(nil, hit("https://s.it/1", nil))})
	c.cfg.WebSearchTimeoutSec = 2
	start := time.Now()
	res := mustSearch(t, c, SearchParams{Query: "q"})
	if urlsOf(res) != "https://s.it/1" || time.Since(start) >= 2*time.Second {
		t.Errorf("urls %q after %s", urlsOf(res), time.Since(start))
	}
}

func TestSearch_CancelledCallMakesNoSecondCall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, f := searchClient(t, map[string]http.HandlerFunc{
		"ddg":       func(w http.ResponseWriter, r *http.Request) { cancel(); hangs(w, r) },
		"startpage": answering(nil, hit("https://s.it/1", nil)),
	})
	if _, err := c.Search(ctx, SearchParams{Query: "q"}); err == nil {
		t.Error("a cancelled search returned results")
	}
	if f.asked() != "ddg" {
		t.Errorf("asked %q", f.asked())
	}
}

func TestSearch_NewsKeepsOnlyThePeriod(t *testing.T) {
	ago := func(days int) int64 { return time.Now().AddDate(0, 0, -days).Unix() }
	c, _ := searchClient(t, map[string]http.HandlerFunc{
		"ddg":   failing(captcha),
		"brave": answering(nil, hit("https://n.it/3", ago(3)), hit("https://n.it/20", ago(20)), hit("https://n.it/undated", nil)),
	})
	if got := urlsOf(mustSearch(t, c, SearchParams{Query: "q", Category: "news", TimeRange: "week"})); got != "https://n.it/3" {
		t.Errorf("urls = %q", got)
	}
}

// DuckDuckGo's HTML page, the second engine of a news search on a domain, dates nothing, and Brave
// ignores the period: what they found is dropped, and "nothing found" would be false.
func TestSearch_NewsNotDatedInsideThePeriodIsNotAnEmptyAnswer(t *testing.T) {
	old := time.Now().AddDate(0, 0, -20).Unix()
	for name, tc := range map[string]struct {
		engines map[string]http.HandlerFunc
		domains []string
		asked   string
	}{
		"undated, on a domain": {map[string]http.HandlerFunc{"startpage": failing(captcha), "ddg": answering(nil, hit("https://ansa.it/1", nil))},
			[]string{"ansa.it"}, "startpage,ddg,startpage,ddg"},
		"all too old": {map[string]http.HandlerFunc{"ddg": failing(captcha), "brave": answering(nil, hit("https://n.it/20", old))},
			nil, "ddg,brave,ddg,brave"},
	} {
		t.Run(name, func(t *testing.T) {
			c, f := searchClient(t, tc.engines)
			for range 2 {
				_, err := c.Search(context.Background(), SearchParams{Query: "q", Category: "news", TimeRange: "week", Domains: tc.domains})
				assertWebErr(t, err, CodeSearchUnavailable, ReasonNothingDated)
			}
			if f.asked() != tc.asked {
				t.Errorf("the failure was cached: asked %q", f.asked())
			}
		})
	}
	// An article on another site is no news of the period either way.
	c, _ := searchClient(t, map[string]http.HandlerFunc{"startpage": answering(nil, hit("https://other.it/1", nil))})
	if res := mustSearch(t, c, SearchParams{Query: "q", Category: "news", TimeRange: "week", Domains: []string{"ansa.it"}}); len(res) != 0 {
		t.Errorf("results = %+v", res)
	}
}

func TestSearch_NewsWithoutPeriodKeepsUndated(t *testing.T) {
	c, _ := searchClient(t, map[string]http.HandlerFunc{"ddg": answering(nil, hit("https://n.it/undated", nil))})
	if got := urlsOf(mustSearch(t, c, SearchParams{Query: "q", Category: "news"})); got != "https://n.it/undated" {
		t.Errorf("urls = %q", got)
	}
}

// 4get dates come from PHP's strtotime, which answers false for a date it cannot read.
func TestSearch_AnUnreadableDateIsNoDate(t *testing.T) {
	c, _ := searchClient(t, map[string]http.HandlerFunc{"ddg": answering(nil, hit("https://n.it/1", false))})
	res := mustSearch(t, c, SearchParams{Query: "q", Category: "news", IncludeMetadata: true})
	if len(res) != 1 || res[0].Metadata.PublishedAt != nil {
		t.Errorf("results = %+v", res)
	}
}

func TestSearch_DomainPostFilter(t *testing.T) {
	c, _ := searchClient(t, map[string]http.HandlerFunc{
		"startpage": answering(nil, hit("https://ansa.it/1", nil), hit("https://www.ansa.it/2", nil), hit("https://notansa.it/3", nil)),
	})
	got := urlsOf(mustSearch(t, c, SearchParams{Query: "q", Domains: []string{"ansa.it"}}))
	if got != "https://ansa.it/1 https://www.ansa.it/2" {
		t.Errorf("urls = %q", got)
	}
}

func TestSearch_AnswersAreCachedPerShape(t *testing.T) {
	c, f := searchClient(t, map[string]http.HandlerFunc{"ddg": answering(nil, hit("https://a.it/1", nil), hit("https://a.it/2", nil))})
	mustSearch(t, c, SearchParams{Query: "q"})
	mustSearch(t, c, SearchParams{Query: "q"})
	if f.asked() != "ddg" {
		t.Errorf("a repeat was not served from the cache: asked %q", f.asked())
	}
	if got := mustSearch(t, c, SearchParams{Query: "q", MaxResults: 1}); len(got) != 1 {
		t.Errorf("max_results was served the other shape: %d results", len(got))
	}
}

func TestValidHostname(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"wikipedia.org", "wikipedia.org"},
		{"WIKIPEDIA.ORG", "wikipedia.org"},
		{"  example.com  ", "example.com"},
		{"", ""},                    // empty
		{"https://example.com", ""}, // scheme (contains :/ )
		{"example.com/path", ""},    // path
		{"example.com:8080", ""},    // port
		{"example.com?q=1", ""},     // query
		{"two words.com", ""},       // space
	}
	for _, tt := range tests {
		if got := validHostname(tt.in); got != tt.want {
			t.Errorf("validHostname(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestDomainAllowed(t *testing.T) {
	tests := []struct {
		name    string
		rawURL  string
		domains []string
		want    bool
	}{
		{"empty set allows all", "https://anything.test/x", nil, true},
		{"exact match", "https://wikipedia.org/Go", []string{"wikipedia.org"}, true},
		{"subdomain suffix match", "https://en.wikipedia.org/Go", []string{"wikipedia.org"}, true},
		{"non-match", "https://example.com/x", []string{"wikipedia.org"}, false},
		{"suffix-but-not-dot-boundary", "https://notwikipedia.org/x", []string{"wikipedia.org"}, false},
		{"case-insensitive host", "https://EN.WIKIPEDIA.ORG/x", []string{"wikipedia.org"}, true},
		{"empty domain entry skipped, no match", "https://example.com/x", []string{"", "wikipedia.org"}, false},
		{"unparseable URL dropped", "://bad url", []string{"wikipedia.org"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := domainAllowed(tt.rawURL, tt.domains); got != tt.want {
				t.Errorf("domainAllowed(%q, %v) = %v, want %v", tt.rawURL, tt.domains, got, tt.want)
			}
		})
	}
}

// TestConvIDFrom covers the no-convID branch: a ctx without a stamped convID yields
// the empty string (the pin cache then keys by "").
func TestConvIDFrom(t *testing.T) {
	if got := convIDFrom(context.Background()); got != "" {
		t.Errorf("convIDFrom(empty ctx) = %q, want \"\"", got)
	}
	if got := convIDFrom(withConvID(context.Background(), "conv-7")); got != "conv-7" {
		t.Errorf("convIDFrom(stamped ctx) = %q, want conv-7", got)
	}
}

func assertWebErr(t *testing.T, err error, code, reason string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want WebError %s/%s, got nil", code, reason)
	}
	we, ok := AsWebError(err)
	if !ok {
		t.Fatalf("want *WebError, got %T: %v", err, err)
	}
	if we.Code != code || we.Reason != reason {
		t.Errorf("want %s/%s, got %s/%s", code, reason, we.Code, we.Reason)
	}
}
