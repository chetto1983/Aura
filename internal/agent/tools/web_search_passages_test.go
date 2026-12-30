package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/web"
)

// pagesByURL is a site for each address: its text, an error, or, with neither, a page that never opens.
type pagesByURL struct {
	texts map[string]string
	errs  map[string]error
	mu    sync.Mutex
	asked []string
	conv  string
}

func (p *pagesByURL) Fetch(ctx context.Context, convID, url string) (web.Page, error) {
	p.mu.Lock()
	p.asked, p.conv = append(p.asked, url), convID
	p.mu.Unlock()
	if text, ok := p.texts[url]; ok {
		return web.Page{URL: url, ContentMD: text}, nil
	}
	if err, ok := p.errs[url]; ok {
		return web.Page{}, err
	}
	<-ctx.Done()
	return web.Page{}, ctx.Err()
}

const reviewPage = `# The review

` + "Filler about the shop, its history and its newsletter. Filler about the shop, its history and its newsletter.\n\n" + `
The mini PC draws 8.9 W when idle and 21 W under load, says [the lab](https://lab.example/a_(b)?q=1 "title").

Filler about cookies and partners. Filler about cookies and partners. Filler about cookies and partners.

| Memory | up to 16 GB |
`

func searchThrough(t *testing.T, pages fetchEngine, results []web.Result) []searchHit {
	t.Helper()
	ws := &WebSearch{Engine: &fakeSearchEngine{results: results}, Pages: pages}
	res, err := ws.Execute(ctxWith(t, "sess-pages", "call-pages"), json.RawMessage(`{"query":"mini PC idle load W memory"}`))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Results []searchHit `json:"results"`
	}
	if err := json.Unmarshal([]byte(res.Preview), &out); err != nil {
		t.Fatalf("%v in %q", err, res.Preview)
	}
	return out.Results
}

func TestWebSearchGivesThePartsThatAnswer(t *testing.T) {
	results := make([]web.Result, 7)
	pages := &pagesByURL{texts: map[string]string{}, errs: map[string]error{}}
	for i := range results {
		results[i] = web.Result{Title: "T", URL: fmt.Sprintf("https://s%d.example/", i), Snippet: "s"}
		pages.texts[results[i].URL] = reviewPage
	}
	delete(pages.texts, results[1].URL)
	pages.errs[results[1].URL] = errors.New("403")
	hits := searchThrough(t, pages, results)
	if len(hits) != 7 || len(pages.asked) != searchPagesRead || pages.conv != "sess-pages" {
		t.Fatalf("%d results, pages asked %v for %q", len(hits), pages.asked, pages.conv)
	}
	for i, hit := range hits {
		if hit.Title != "T" || hit.URL != results[i].URL || hit.Snippet != "s" {
			t.Errorf("result %d = %+v", i, hit)
		}
		read := i < searchPagesRead && i != 1
		if (hit.Passages != "") != read {
			t.Errorf("result %d has passages %q", i, hit.Passages)
		}
	}
	got := hits[0].Passages
	for _, want := range []string{"8.9 W when idle and 21 W under load, says the lab.", "up to 16 GB"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing in %q", want, got)
		}
	}
	if strings.Contains(got, "lab.example") {
		t.Errorf("an address in %q", got)
	}
}

// A page that hangs holds the search for the time given to all of them, and the others are not lost.
func TestReadHitsWaitsNoLongerThanItsTime(t *testing.T) {
	results := []web.Result{{URL: "https://hangs.example/"}, {URL: "https://opens.example/"}}
	pages := &pagesByURL{texts: map[string]string{"https://opens.example/": reviewPage}}
	started := time.Now()
	hits := readHits(context.Background(), pages, "idle load", results, 50*time.Millisecond)
	if took := time.Since(started); took > 5*time.Second {
		t.Fatalf("took %s", took)
	}
	if hits[0].Passages != "" || hits[1].Passages == "" {
		t.Fatalf("hits = %+v", hits)
	}
}

func TestPassagesFor(t *testing.T) {
	long := strings.Repeat("è già così ", 400) + "consumo 9 W"
	numbered := ""
	for i := range 12 {
		numbered += fmt.Sprintf("%d %s watt\n\n", i, strings.Repeat("z ", 230))
	}
	for name, tc := range map[string]struct {
		query, page string
		want        func(string) bool
	}{
		"nothing of the query": {"tariffa", reviewPage, func(s string) bool { return s == "" }},
		"an empty page":        {"idle", "", func(s string) bool { return s == "" }},
		"a line with no end":   {"consumo", long, func(s string) bool { return strings.HasSuffix(s, "consumo 9 W") && len(s) <= passageBytes }},
		"four parts, in order": {"watt", numbered, func(s string) bool {
			return strings.Count(s, passageGap) == 3 && s[0] < s[strings.LastIndex(s, "…")+4]
		}},
		"letters outside of ASCII": {"потребление", "x\n\n" + strings.Repeat("слово ", 100) + "\nпотребление 9 Вт", func(s string) bool { return strings.Contains(s, "9 Вт") }},
	} {
		if got := passagesFor(tc.query, tc.page); !tc.want(got) || !utf8.ValidString(got) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
