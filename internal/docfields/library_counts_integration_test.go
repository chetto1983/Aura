//go:build arcadedb_integration

package docfields

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/google/uuid"
)

// countsLibrary is officeLibrary with every shape the counts tell apart: a document with a
// counterparty and two tags, one whose only tag was removed again, an image, two documents with
// the same bytes, and one the operator reviewed.
func countsLibrary(t *testing.T) (*Store, context.Context, string, *arcadedb.Client, Label) {
	t.Helper()
	s, ctx, id, fattura := officeLibrary(t)
	c, err := s.tenants.For(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"chat/d.pdf", "chat/e.docx", "chat/foto.png", "chat/f.txt", "uploads/f copia.txt"} {
		indexDocument(t, c, key, "2026-10-18 13:00:00.000", key)
	}
	acme := saved(t, s, ctx, id, Label{Kind: KindCounterparty, Name: "Acme"}).ID
	uno, due := saved(t, s, ctx, id, Label{Kind: KindTag, Name: "Uno"}).ID, saved(t, s, ctx, id, Label{Kind: KindTag, Name: "Due"}).ID
	tag := func(key string) Value { return Value{Field: FieldTag, ValueKey: key} }
	for _, edit := range []struct {
		key  string
		diff Diff
	}{
		{"chat/d.pdf", Diff{Set: []Value{{Field: FieldCounterparty, ValueKey: acme}, tag(uno), tag(due)}}},
		{"chat/e.docx", Diff{Set: []Value{tag(uno)}}},
		{"chat/e.docx", Diff{Remove: []ValueRef{tag(uno).ref()}}},
	} {
		if err := s.ApplyToDocuments(ctx, id, []string{docID(edit.key)}, edit.diff); err != nil {
			t.Fatal(err)
		}
	}
	if err := reviewAll(s, ctx, id, docID("chat/a.pdf")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET raw_sha256 = 'aaa1' WHERE source_key IN ['chat/f.txt', 'uploads/f copia.txt']", nil); err != nil {
		t.Fatal(err)
	}
	markFilled(t, c)
	return s, ctx, id, c, fattura
}

// assertReadsAsScanned compares readLibrary with the scan's two statements: the counts as the
// JSON the page receives, where a missing map or an extra zero shows too, and the page's rows.
func assertReadsAsScanned(t *testing.T, c *arcadedb.Client, where string, params map[string]any, page libraryPage, top int) ListResult {
	t.Helper()
	ctx := context.Background()
	want, _, err := countByScan(ctx, c, where, params)
	if err != nil {
		t.Fatal(err)
	}
	wantRows, err := c.Query(ctx, page.statement(where, ""), params)
	if err != nil {
		t.Fatal(err)
	}
	got, rows, ingested, err := readLibrary(ctx, c, where, params, page, top)
	if err != nil || !ingested {
		t.Fatalf("ingested %v, err %v", ingested, err)
	}
	if got, want := asJSON(t, got), asJSON(t, want); got != want {
		t.Errorf("counts = %s\nwant     %s", got, want)
	}
	if got, want := asJSON(t, rows), asJSON(t, wantRows); got != want {
		t.Errorf("rows = %s\nwant   %s", got, want)
	}
	return got
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// waitForIndexes returns once the server counts all three facets from their index. While it builds
// one it counts the records itself, which no production type says.
func waitForIndexes(t *testing.T, c *arcadedb.Client) {
	t.Helper()
	ctx := context.Background()
	database, err := c.Query(ctx, "SELECT name FROM schema:database", nil)
	if err != nil || len(database) != 1 {
		t.Fatalf("the database's name = %v, %v", database, err)
	}
	statement := libraryPage{order: "source_key", limit: 1}.statement("1 = 1", facetsClause(facetTop))
	body := asJSON(t, map[string]any{"language": "sql", "command": statement})
	var answer struct {
		Facets map[string]struct{ Source string }
	}
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			os.Getenv("ARCADEDB_URL")+"/api/v1/query/"+str(database[0]["name"]), strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.SetBasicAuth(envOr("ARCADEDB_USER", "root"), os.Getenv("ARCADEDB_PASSWORD"))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		err = json.NewDecoder(resp.Body).Decode(&answer)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("http %d, %v", resp.StatusCode, err)
		}
		if !slices.ContainsFunc(facetProperties, func(p string) bool { return answer.Facets[p].Source != "index" }) {
			return
		}
	}
	t.Fatalf("the indexes do not answer after 30 s: %v", answer.Facets)
}

func TestLibraryCountsMatchTheScan(t *testing.T) {
	s, ctx, id, c, fattura := countsLibrary(t)
	compare := func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			q     ListQuery
			total int
		}{
			{"none", ListQuery{}, 7},
			{"every file", ListQuery{FileType: "all"}, 8},
			{"a type", ListQuery{Fields: arcadedb.FieldFilter{Types: []string{fattura.ID}}}, 2},
			{"a counterparty", ListQuery{Fields: arcadedb.FieldFilter{Counterparties: []string{counterpartyNamed(t, s, id, "Acme")[0].ID}}}, 1},
			{"no tags", ListQuery{Unassigned: []string{"tags"}, Fields: arcadedb.FieldFilter{IncludeUnreviewed: true}}, 5},
			{"to review", ListQuery{NeedsReview: true}, 1},
			{"inbox", ListQuery{Inbox: true}, 6},
			{"duplicates", ListQuery{DuplicatesOnly: true}, 2},
			{"a name search", ListQuery{Search: "a", SearchMode: "name"}, 7},
			{"a later page by name", ListQuery{Sort: "file_name", Offset: 1, Limit: 2}, 7},
			{"nothing", ListQuery{Search: "nessuno", SearchMode: "name"}, 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				sc, err := s.libraryScope(ctx, id, tc.q)
				if err != nil {
					t.Fatal(err)
				}
				where, params := sc.where, sc.params
				order, err := listOrder(tc.q.Sort)
				if err != nil {
					t.Fatal(err)
				}
				page := libraryPage{order: order, skip: tc.q.Offset, limit: cmp.Or(tc.q.Limit, defaultPageSize)}
				if got := assertReadsAsScanned(t, c, where, params, page, facetTop); got.Total != tc.total {
					t.Errorf("total = %d, want %d", got.Total, tc.total)
				}
				_, facets, err := c.QueryTermFacets(ctx, page.statement(where, facetsClause(facetTop)), params, facetProperties...)
				if err != nil || facets.Incomplete != "" {
					t.Errorf("the facets did not answer: %q, %v", facets.Incomplete, err)
				}
			})
		}
	}
	waitForIndexes(t, c)
	t.Run("with the indexes", compare)
	for _, property := range []string{"df_type", "df_counterparty", "df_tagsbyitem"} {
		if _, err := c.Command(ctx, "DROP INDEX `IndexedDocument["+property+"]_columnar`", nil); err != nil {
			t.Fatal(err)
		}
	}
	// What a page gets while the indexes are being built: the server counts the records.
	t.Run("without the indexes", compare)
}

func TestLibraryCountsFollowAnEditAtOnce(t *testing.T) {
	s, ctx, id, c, fattura := countsLibrary(t)
	waitForIndexes(t, c)
	logged := scanWarnings(t)
	before, err := s.List(ctx, id, ListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	from, to := fattura.ID, saved(t, s, ctx, id, Label{Kind: KindType, Name: "Ordine"}).ID
	for i := range 10 {
		if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/a.pdf")}, Diff{Set: []Value{{Field: FieldType, ValueKey: to}}}); err != nil {
			t.Fatal(err)
		}
		after, err := s.List(ctx, id, ListQuery{})
		if err != nil {
			t.Fatal(err)
		}
		was, is := before.Facets["type"], after.Facets["type"]
		if is[from] != was[from]-1 || is[to] != was[to]+1 || after.Total != before.Total {
			t.Fatalf("edit %d, %s to %s: %v of %d, was %v of %d", i, from, to, is, after.Total, was, before.Total)
		}
		before, from, to = after, to, from
	}
	if logged.Len() > 0 {
		t.Errorf("the facets did not answer: %s", logged)
	}
}

func TestLibraryCountsFallBackWhenAFieldHoldsMoreValues(t *testing.T) {
	s, ctx, id, c, _ := countsLibrary(t)
	if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/c.txt")}, Diff{Set: []Value{{Field: FieldType, ValueKey: saved(t, s, ctx, id, Label{Kind: KindType, Name: "Ordine"}).ID}}}); err != nil {
		t.Fatal(err)
	}
	sc, err := s.libraryScope(ctx, id, ListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	where, params := sc.where, sc.params
	logged := scanWarnings(t)
	got := assertReadsAsScanned(t, c, where, params, libraryPage{order: "source_key", limit: 2}, 1)
	if len(got.Facets["type"]) != 2 {
		t.Errorf("types = %v, want both", got.Facets["type"])
	}
	assertScannedOnce(t, logged, "df_type: values left out")
}

func TestLibraryCountsFallBackWhenTheServerRefuses(t *testing.T) {
	s, ctx, id, c, _ := countsLibrary(t)
	sc, err := s.libraryScope(ctx, id, ListQuery{Search: "chat", SearchMode: "name"})
	if err != nil {
		t.Fatal(err)
	}
	where, params := sc.where, sc.params
	page := libraryPage{order: "source_key", limit: 2}
	_, _, err = c.QueryTermFacets(ctx, page.statement(where, facetsClause(facetTop+1)), params, facetProperties...)
	var refusal *arcadedb.ServerError
	if !errors.As(err, &refusal) || refusal.Status != http.StatusBadRequest {
		t.Fatalf("TOP %d: err = %v, want the server's 400", facetTop+1, err)
	}
	logged := scanWarnings(t)
	assertReadsAsScanned(t, c, where, params, page, facetTop+1)
	assertScannedOnce(t, logged, "http 400")
}

func assertScannedOnce(t *testing.T, logged *bytes.Buffer, reason string) {
	t.Helper()
	if got := logged.String(); strings.Count(got, "document library counted by scan") != 1 || !strings.Contains(got, reason) {
		t.Errorf("logged %q, want one answer by scan because of %q", got, reason)
	}
}

func TestLibraryOfNothingIngested(t *testing.T) {
	s, ctx := liveStore(t)
	sc, err := s.libraryScope(ctx, uuid.NewString(), ListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	c, where, params := sc.client, sc.where, sc.params
	logged := scanWarnings(t)
	result, rows, ingested, err := readLibrary(ctx, c, where, params, libraryPage{order: "source_key", limit: 1}, facetTop)
	if err != nil || ingested || len(rows) != 0 {
		t.Fatalf("ingested %v, rows %v, err %v", ingested, rows, err)
	}
	if got, want := asJSON(t, result), `{"rows":[],"total":0,"facets":{"counterparty":{},"tags":{},"type":{},"unassigned":{}}}`; got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if logged.Len() > 0 {
		t.Errorf("an empty library was logged: %s", logged)
	}
}

// A cancelled request returns its error: a second statement would count for nobody.
func TestLibraryCountsDoNotFallBackWhenTheRequestIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		cancel()
		<-r.Context().Done()
	}))
	defer srv.Close()
	c, err := arcadedb.New(arcadedb.Config{BaseURL: srv.URL, Database: "aura", User: "root", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, err = readLibrary(ctx, c, "1 = 1", nil, libraryPage{order: "source_key", limit: 1}, facetTop)
	if !errors.Is(err, context.Canceled) || requests.Load() != 1 {
		t.Fatalf("err = %v after %d requests, want the cancellation after one", err, requests.Load())
	}
}
