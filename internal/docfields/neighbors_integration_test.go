//go:build arcadedb_integration

package docfields

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/testenv"
)

// neighborsNames are the names that make an order hard: the same name three times, a capital, two
// accents, an emoji, a fullwidth letter, digits that sort as text, LIKE's wildcards and a quote.
// The png and the nameless one are outside the default file type.
var neighborsNames = []string{"a.pdf", "A.pdf", "a.pdf", "è.pdf", "é.pdf", "\U0001F600.pdf", "10.pdf", "9.pdf",
	"x%.pdf", "x'.pdf", "a.pdf", "Zeta.docx", "Ａ.pdf", "foto.png", "nota.txt", "b.xlsx", "", " x.pdf", "a b.pdf", "x_.pdf"}

// neighborsLibrary indexes neighborsNames under keys that sort apart from the names, on three
// indexed_at values, one document never stamped, a third with no document date and the rest on
// two, every fourth an invoice, and every fifth reviewed out of the inbox.
func neighborsLibrary(t *testing.T) (*Store, context.Context, string, Label) {
	t.Helper()
	s, ctx, id, c := indexedLibrary(t)
	fattura, _ := officeLabels(t, s, ctx, id, c)
	prefixes := []string{"b", "A", "\U0001F600", "é", "a"}
	var reviewed []string
	for i, name := range neighborsNames {
		key := fmt.Sprintf("%s/%02d", prefixes[i%len(prefixes)], i)
		var at any = fmt.Sprintf("2026-01-0%d 10:00:00.000", 1+i%3)
		if i == 16 {
			at = nil
		}
		if _, err := c.Command(ctx, "INSERT INTO IndexedDocument SET search_document_id = :id, source_key = :k, file_name = :n, size_bytes = 1, indexed_at = :at",
			map[string]any{"id": docID(key), "k": key, "n": name, "at": at}); err != nil {
			t.Fatal(err)
		}
		var set []Value
		if i%3 != 0 {
			set = append(set, Value{Field: FieldDocumentDate, ValueKey: []string{"2026-03-01", "2025-12-31"}[i%2]})
		}
		if i%4 == 0 {
			set = append(set, Value{Field: FieldType, ValueKey: fattura.ID})
		}
		if set != nil {
			if err := s.ApplyToDocuments(ctx, id, []string{docID(key)}, Diff{Set: set}); err != nil {
				t.Fatal(err)
			}
		}
		if i%5 == 1 {
			reviewed = append(reviewed, docID(key))
		}
	}
	if err := s.ReviewDocuments(ctx, id, reviewed); err != nil {
		t.Fatal(err)
	}
	markFilled(t, c)
	return s, ctx, id, fattura
}

var neighborsSorts = []string{"", "-indexed_at", "indexed_at", "file_name", "-file_name", "document_date", "-document_date"}

func neighborsFilters(fattura Label) map[string]ListQuery {
	return map[string]ListQuery{
		"default": {},
		"all":     {FileType: "all"},
		"a type":  {FileType: "all", Fields: arcadedb.FieldFilter{Types: []string{fattura.ID}, IncludeUnreviewed: true}},
		"inbox":   {FileType: "all", Inbox: true},
	}
}

// listIDs is the whole list q names, as the list itself reads it.
func listIDs(t *testing.T, s *Store, ctx context.Context, id string, q ListQuery) []string {
	t.Helper()
	q.Offset, q.Limit, q.Counts = 0, maxPageSize, CountNone
	result, err := s.List(ctx, id, q)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(result.Rows))
	for _, row := range result.Rows {
		ids = append(ids, row.ID)
	}
	return ids
}

// besideIn is what Neighbors must answer for the document at i of ids.
func besideIn(ids []string, i int) Neighbors {
	at := func(j int) string {
		if j < 0 || j >= len(ids) {
			return ""
		}
		return ids[j]
	}
	return Neighbors{Position: &i, Previous: at(i - 1), Next: at(i + 1)}
}

func sameNeighbors(a, b Neighbors) bool {
	return a.Previous == b.Previous && a.Next == b.Next && (a.Position == nil) == (b.Position == nil) &&
		(a.Position == nil || *a.Position == *b.Position)
}

func (n Neighbors) String() string {
	if n.Position == nil {
		return fmt.Sprintf("{nowhere %q %q}", n.Previous, n.Next)
	}
	return fmt.Sprintf("{%d %q %q}", *n.Position, n.Previous, n.Next)
}

// assertNeighbors asks where ids[i] stands, opened from the page at offset.
func assertNeighbors(t *testing.T, s *Store, ctx context.Context, id string, q ListQuery, ids []string, i, offset int) {
	t.Helper()
	q.Offset, q.Limit = offset, 5
	got, err := s.Neighbors(ctx, id, ids[i], q)
	if want := besideIn(ids, i); err != nil || !sameNeighbors(got, want) {
		t.Errorf("sort %q, %s at %d, from offset %d: %v, %v; want %v", q.Sort, ids[i], i, offset, got, err, want)
	}
}

func TestNeighborsAgreeWithTheList(t *testing.T) {
	s, ctx, id, fattura := neighborsLibrary(t)
	for name, filter := range neighborsFilters(fattura) {
		for _, sort := range neighborsSorts {
			q := filter
			q.Sort = sort
			ids := listIDs(t, s, ctx, id, q)
			if len(ids) < 4 {
				t.Fatalf("%s: a list of %d says nothing", name, len(ids))
			}
			for i := range ids {
				for _, offset := range []int{i / 5 * 5, 0, len(ids) + 50} {
					assertNeighbors(t, s, ctx, id, q, ids, i, offset)
				}
			}
		}
	}
}

// The address names the page the document stood on when the list was read; since then a document
// before it left the list, or one arrived. Each document is asked from the page that starts just
// after it and from the page that ends just before it.
func TestNeighborsAfterTheListShrank(t *testing.T) {
	s, ctx, id, fattura := neighborsLibrary(t)
	for _, filter := range neighborsFilters(fattura) {
		for _, sort := range []string{"", "file_name", "-document_date"} {
			q := filter
			q.Sort = sort
			ids := listIDs(t, s, ctx, id, q)
			for i := range ids {
				assertNeighbors(t, s, ctx, id, q, ids, i, i+1)
				if i >= 5 {
					assertNeighbors(t, s, ctx, id, q, ids, i, i-5)
				}
			}
		}
	}
	// "Reviewed, save and next" in the inbox: the next one moves one place up from the address.
	inbox := ListQuery{FileType: "all", Inbox: true, Sort: "file_name"}
	before := listIDs(t, s, ctx, id, inbox)
	if err := s.ReviewDocuments(ctx, id, []string{before[4]}); err != nil {
		t.Fatal(err)
	}
	after := listIDs(t, s, ctx, id, inbox)
	if len(after) != len(before)-1 || after[4] != before[5] {
		t.Fatalf("the inbox after a review = %v, from %v", after, before)
	}
	assertNeighbors(t, s, ctx, id, inbox, after, 4, 5)
}

func TestNeighborsOfADocumentTheFilterRefuses(t *testing.T) {
	s, ctx, id, _ := neighborsLibrary(t)
	inbox := ListQuery{FileType: "all", Inbox: true}
	reviewed := listIDs(t, s, ctx, id, ListQuery{FileType: "all"})[0]
	if err := s.ReviewDocuments(ctx, id, []string{reviewed}); err != nil {
		t.Fatal(err)
	}
	other, otherCtx, otherID, _ := indexedLibrary(t)
	for name, ask := range map[string]func() (Neighbors, error){
		"an unknown id":         func() (Neighbors, error) { return s.Neighbors(ctx, id, "doc:chat/nowhere.pdf", inbox) },
		"a reviewed document":   func() (Neighbors, error) { return s.Neighbors(ctx, id, reviewed, inbox) },
		"another identity's id": func() (Neighbors, error) { return other.Neighbors(otherCtx, otherID, reviewed, ListQuery{}) },
		"nothing ingested": func() (Neighbors, error) {
			return s.Neighbors(ctx, uuid.NewString(), reviewed, ListQuery{Sort: "file_name"})
		},
	} {
		if got, err := ask(); err != nil || !sameNeighbors(got, Neighbors{}) {
			t.Errorf("%s: %v, %v; want nothing and no error", name, got, err)
		}
	}
	if _, err := s.Neighbors(ctx, id, reviewed, ListQuery{Sort: "size"}); err == nil {
		t.Error("an unknown sort was answered")
	}
}

// countRequests points the test's clients at a proxy in front of ArcadeDB that counts what it
// forwards.
func countRequests(t *testing.T) *atomic.Int32 {
	t.Helper()
	raw := testenv.Require(t, "ARCADEDB_URL")
	target, err := url.Parse(raw)
	if err != nil || target.Host == "" {
		t.Fatalf("ARCADEDB_URL %q is not a URL with a host: %v", raw, err)
	}
	var requests atomic.Int32
	proxy := httputil.NewSingleHostReverseProxy(target)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ARCADEDB_URL", srv.URL)
	return &requests
}

// The list's page answers when the document is there with both sides in view: one request. Its
// own place costs the page, its values, the count and one read on each side. The library is
// complete, as it stays once completed: until then each request also reads the mark.
func TestNeighborsReadThePageFirst(t *testing.T) {
	requests := countRequests(t)
	s, ctx, id, _ := neighborsLibrary(t)
	client, err := s.tenants.For(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	completeStored(t, s, ctx, id, client)
	q := ListQuery{FileType: "all", Sort: "file_name", Limit: 5}
	ids := listIDs(t, s, ctx, id, q)
	for _, c := range []struct {
		name       string
		at, offset int
		requests   int32
	}{
		{"inside its page", 7, 5, 1},
		{"first of the list", 0, 0, 1},
		{"first of its page", 5, 5, 1},
		{"last of the list", len(ids) - 1, len(ids) / 5 * 5, 1},
		{"on the window's first row", 3, 5, 5},
		{"on the window's last row", 11, 5, 5},
		{"far from its page", 15, 0, 5},
	} {
		q.Offset = c.offset
		requests.Store(0)
		got, err := s.Neighbors(ctx, id, ids[c.at], q)
		if n := requests.Load(); err != nil || !sameNeighbors(got, besideIn(ids, c.at)) || n != c.requests {
			t.Errorf("%s: %v, %v after %d requests; want %v after %d", c.name, got, err, n, besideIn(ids, c.at), c.requests)
		}
	}
}
