//go:build arcadedb_integration

package docfields

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// contentLibrary is an indexed library with the full-text index the ingest pins on Passage.text.
func contentLibrary(t *testing.T) (*Store, context.Context, string, *arcadedb.Client) {
	t.Helper()
	s, ctx, id, c := indexedLibrary(t)
	for _, q := range []string{
		"CREATE PROPERTY Passage.text STRING",
		"CREATE INDEX ON Passage (text) FULL_TEXT METADATA {analyzer:'org.apache.lucene.analysis.standard.StandardAnalyzer'}",
	} {
		if _, err := c.Command(ctx, q, nil); err != nil {
			t.Fatal(err)
		}
	}
	return s, ctx, id, c
}

// addPassage gives a document one more passage, at ordinal n.
func addPassage(t *testing.T, c *arcadedb.Client, key string, n int, text string) {
	t.Helper()
	passage := key + "#" + string(rune('0'+n))
	mergePassage(t, c, passage, key)
	if _, err := c.Command(context.Background(), "UPDATE Passage SET text = :text, ordinal = :n WHERE passage_key = :p",
		map[string]any{"text": text, "n": n, "p": passage}); err != nil {
		t.Fatal(err)
	}
}

// searchCounter routes ArcadeDB through a proxy that counts the statements reading the
// full-text index of the passages.
func searchCounter(t *testing.T) *atomic.Int64 {
	t.Helper()
	target, err := url.Parse(os.Getenv("ARCADEDB_URL"))
	if err != nil || target.Host == "" {
		t.Fatalf("ARCADEDB_URL %q", os.Getenv("ARCADEDB_URL"))
	}
	var searches atomic.Int64
	proxy := httputil.NewSingleHostReverseProxy(target)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte("SEARCH_INDEX('Passage[text]'")) {
			searches.Add(1)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	t.Setenv("ARCADEDB_URL", server.URL)
	return &searches
}

func TestContentSearchReadsTheIndexOnce(t *testing.T) {
	searches := searchCounter(t)
	s, ctx, id, c := contentLibrary(t)
	for i, key := range []string{"chat/a.txt", "chat/b.txt", "chat/c.txt"} {
		indexDocument(t, c, key, "2026-12-14 10:0"+string(rune('0'+i))+":00.000", "the valve leaks at the flange")
	}
	// Each request comes a ttl after the last, so none finds the search remembered.
	at := memoryStart
	s.now = func() time.Time { return at }
	fresh := func() { at = at.Add(searchMemoryTTL); searches.Store(0) }
	q := ListQuery{Search: "valve leaks", SearchMode: "content", Fields: arcadedb.FieldFilter{IncludeUnreviewed: true}}
	for _, mode := range []CountMode{CountFacets, CountTotal, CountOnly, CountNone} {
		q.Counts = mode
		fresh()
		if _, err := s.List(ctx, id, q); err != nil {
			t.Fatal(err)
		}
		if n := searches.Load(); n != 1 {
			t.Errorf("List counts=%q searched the index %d times, want 1", mode, n)
		}
	}
	q.Counts, q.Offset, q.Limit = CountFacets, 40, 1 // a page it is not on: found by its own place
	fresh()
	if _, err := s.Neighbors(ctx, id, docID("chat/b.txt"), q); err != nil {
		t.Fatal(err)
	}
	if n := searches.Load(); n != 1 {
		t.Errorf("Neighbors searched the index %d times, want 1", n)
	}
	fresh()
	if _, err := s.Select(ctx, id, q, nil); err != nil {
		t.Fatal(err)
	}
	if n := searches.Load(); n != 1 {
		t.Errorf("Select searched the index %d times, want 1", n)
	}
	searches.Store(0)
	if _, err := s.List(ctx, id, q); err != nil {
		t.Fatal(err)
	}
	if n := searches.Load(); n != 0 {
		t.Errorf("a List within the ttl searched the index %d times, want 0", n)
	}
}

func TestContentSearchGivesEachRowItsBestPassage(t *testing.T) {
	s, ctx, id, c := contentLibrary(t)
	indexDocument(t, c, "chat/a.txt", "2026-12-14 10:00:00.000", "the pump feeds water")
	addPassage(t, c, "chat/a.txt", 1, "pump feeds pump feeds the tank")
	indexDocument(t, c, "chat/b.txt", "2026-12-14 10:01:00.000", "pump feeds")
	r, err := s.List(ctx, id, ListQuery{Search: "pump feeds", SearchMode: "content", Sort: "file_name"})
	if err != nil {
		t.Fatal(err)
	}
	if got := keysOf(r.Rows); !slices.Equal(got, []string{"chat/a.txt", "chat/b.txt"}) {
		t.Fatalf("rows = %v", got)
	}
	if m := r.Rows[0].Match; m == nil || m.Text != "pump feeds pump feeds the tank" || m.Locator != "ordinal=1" {
		t.Errorf("a.txt match = %+v, want its second passage, the one its score ranks first", m)
	}
	if m := r.Rows[1].Match; m == nil || m.Text != "pump feeds" {
		t.Errorf("b.txt match = %+v, want its one passage", m)
	}
}

func TestContentSearchCountsWhatItLists(t *testing.T) {
	s, ctx, id, c := contentLibrary(t)
	for i, doc := range []struct{ key, text string }{
		{"chat/a.txt", "check the relief valve"}, {"chat/b.txt", "the relief valve opened"},
		{"chat/c.txt", "nothing about it"}, {"chat/d.txt", "a relief valve twice: relief valve"},
	} {
		indexDocument(t, c, doc.key, "2026-12-14 10:0"+string(rune('0'+i))+":00.000", doc.text)
	}
	q := ListQuery{Search: "relief valve", SearchMode: "content", Sort: "file_name"}
	want := []string{"chat/a.txt", "chat/b.txt", "chat/d.txt"}
	for _, mode := range []CountMode{CountFacets, CountTotal, CountOnly, CountNone} {
		q.Counts = mode
		r, err := s.List(ctx, id, q)
		if err != nil {
			t.Fatal(err)
		}
		wantTotal, wantRows := 3, want
		if mode == CountNone {
			wantTotal = 0
		}
		if mode == CountOnly {
			wantRows = []string{}
		}
		if r.Total != wantTotal || !slices.Equal(keysOf(r.Rows), wantRows) {
			t.Errorf("counts=%q: total %d rows %v, want %d %v", mode, r.Total, keysOf(r.Rows), wantTotal, wantRows)
		}
		if mode == CountFacets && r.Facets["unassigned"]["type"] != 3 {
			t.Errorf("facets = %v, want the three documents counted as without a type", r.Facets)
		}
	}
	q.Counts, q.Limit = CountFacets, 50
	n, err := s.Neighbors(ctx, id, docID("chat/b.txt"), q)
	if err != nil {
		t.Fatal(err)
	}
	if n.Position == nil || *n.Position != 1 || n.Previous != docID("chat/a.txt") || n.Next != docID("chat/d.txt") {
		t.Errorf("neighbours of b = %+v, want position 1 between a and d", n)
	}
	ids, err := s.Select(ctx, id, q, nil)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{docID("chat/a.txt"), docID("chat/b.txt"), docID("chat/d.txt")}) {
		t.Errorf("select = %v", ids)
	}
	r, err := s.List(ctx, id, ListQuery{Search: `5" "pipe \ dn50 è`, SearchMode: "content"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Rows) != 0 {
		t.Errorf("quoted phrase found %v", keysOf(r.Rows))
	}
	indexDocument(t, c, "chat/e.txt", "2026-12-14 10:09:00.000", `a 5" "pipe \ dn50 è here`)
	// A document ingested while the search is remembered shows up once it expires.
	s.now = func() time.Time { return time.Now().UTC().Add(searchMemoryTTL) }
	if r, err = s.List(ctx, id, ListQuery{Search: `5" "pipe \ dn50 è`, SearchMode: "content"}); err != nil {
		t.Fatal(err)
	}
	if got := keysOf(r.Rows); !slices.Equal(got, []string{"chat/e.txt"}) {
		t.Errorf("quoted phrase found %v, want chat/e.txt", got)
	}
}

// TestContentSearchShowsOnlyTheRowsOwnPassage re-ingests b while a search is remembered and moves
// a's remembered best passage to b, as a record id reused by the ingest would: that passage must
// not stand in for b's, nor stay with a.
func TestContentSearchShowsOnlyTheRowsOwnPassage(t *testing.T) {
	s, ctx, id, c := contentLibrary(t)
	indexDocument(t, c, "chat/a.txt", "2026-12-14 10:00:00.000", "pump feeds the tank")
	indexDocument(t, c, "chat/b.txt", "2026-12-14 10:01:00.000", "pump feeds")
	q := ListQuery{Search: "pump feeds", SearchMode: "content", Sort: "file_name"}
	if _, err := s.List(ctx, id, q); err != nil {
		t.Fatal(err)
	}
	// The passages trade documents and the library's version stays the same, so the memory still
	// names each document by the passage that now belongs to the other.
	for _, statement := range []string{
		"UPDATE Passage SET source_key = 'chat/swap' WHERE source_key = 'chat/a.txt'",
		"UPDATE Passage SET source_key = 'chat/a.txt' WHERE source_key = 'chat/b.txt'",
		"UPDATE Passage SET source_key = 'chat/b.txt' WHERE source_key = 'chat/swap'",
	} {
		if _, err := c.Command(ctx, statement, nil); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.List(ctx, id, q)
	if err != nil {
		t.Fatal(err)
	}
	if got := keysOf(r.Rows); !slices.Equal(got, []string{"chat/a.txt", "chat/b.txt"}) {
		t.Fatalf("rows = %v", got)
	}
	if m := r.Rows[0].Match; m != nil {
		t.Errorf("a.txt match = %+v, want none: its passage now belongs to b.txt", m)
	}
	if m := r.Rows[1].Match; m != nil {
		t.Errorf("b.txt match = %+v, want none: its passage now belongs to a.txt", m)
	}
}

func TestContentSearchFindingNothing(t *testing.T) {
	logged := scanWarnings(t)
	s, ctx, id, c := contentLibrary(t)
	indexDocument(t, c, "chat/a.txt", "2026-12-14 10:00:00.000", "the pump feeds water")
	q := ListQuery{Search: "turbine blade", SearchMode: "content"}
	r, err := s.List(ctx, id, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Rows) != 0 || r.Total != 0 || len(r.Facets["type"]) != 0 || len(r.Facets["unassigned"]) != 0 {
		t.Errorf("nothing found = %+v", r)
	}
	if n, err := s.Neighbors(ctx, id, docID("chat/a.txt"), q); err != nil || n.Position != nil {
		t.Errorf("neighbours = %+v, %v", n, err)
	}
	if ids, err := s.Select(ctx, id, q, nil); err != nil || len(ids) != 0 {
		t.Errorf("select = %v, %v", ids, err)
	}
	empty, ctx2 := liveStore(t)
	if r, err := empty.List(ctx2, "0f2f7c1e-5c55-4f0e-9d0b-0000000000e1", q); err != nil || len(r.Rows) != 0 || r.Total != 0 {
		t.Errorf("a library with nothing ingested = %+v, %v", r, err)
	}
	if strings.Contains(logged.String(), "counted by scan") {
		t.Errorf("a search that finds nothing was counted by scan: %q", logged.String())
	}
}

func TestContentSearchKeepsTheSearchOutOfAnError(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	indexDocument(t, c, "chat/a.txt", "2026-12-14 10:00:00.000", "the pump feeds water")
	q := ListQuery{Search: "secret phrase", SearchMode: "content"}
	_, listErr := s.List(ctx, id, q)
	_, neighborsErr := s.Neighbors(ctx, id, docID("chat/a.txt"), q)
	_, selectErr := s.Select(ctx, id, q, nil)
	for name, err := range map[string]error{"List": listErr, "Neighbors": neighborsErr, "Select": selectErr} {
		fault, ok := errors.AsType[*arcadedb.ServerError](err)
		if !ok {
			t.Errorf("%s with no full-text index = %v, want an ArcadeDB fault", name, err)
			continue
		}
		if fault.Detail != "" || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "Passage[text]") {
			t.Errorf("%s fault carries its detail: %q", name, err)
		}
	}
}
