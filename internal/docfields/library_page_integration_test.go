//go:build arcadedb_integration

package docfields

import (
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/google/uuid"
)

// Each mode answers what the full answer would, minus what it did not ask: the same rows, the same
// total, and nothing it would have to make up.
func TestListReadsWhatItsCountsAsk(t *testing.T) {
	s, ctx, id, c, fattura := countsLibrary(t)
	for _, ddl := range []string{"CREATE PROPERTY Passage.text STRING", "CREATE INDEX ON Passage (text) FULL_TEXT"} {
		if _, err := c.Command(ctx, ddl, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddNote(ctx, id, docID("chat/a.pdf"), "pagata a marzo"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		q     ListQuery
		total int
	}{
		{"no filter", ListQuery{}, 7},
		{"every file", ListQuery{FileType: "all"}, 8},
		{"a type", ListQuery{Fields: arcadedb.FieldFilter{Types: []string{fattura.ID}}}, 2},
		{"inbox", ListQuery{Inbox: true}, 6},
		{"a note", ListQuery{FileType: "all", Note: "pagata"}, 1},
		{"a name search", ListQuery{Search: "a", SearchMode: "name"}, 7},
		{"a content search", ListQuery{SearchMode: "content", Search: "Fattura"}, 2},
		{"a search of names and text", ListQuery{Search: "Fattura"}, 2},
		{"a later page by name", ListQuery{Sort: "file_name", Offset: 1, Limit: 2}, 7},
		{"limit one", ListQuery{Limit: 1}, 7},
		{"past the end", ListQuery{Offset: 50}, 7},
		{"nothing", ListQuery{Search: "nessuno"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			list := func(mode CountMode) ListResult {
				t.Helper()
				q := tc.q
				q.Counts = mode
				got, err := s.List(ctx, id, q)
				if err != nil {
					t.Fatalf("%q: %v", mode, err)
				}
				if got.Rows == nil {
					t.Fatalf("%q: rows are nil", mode)
				}
				return got
			}
			full := list(CountFacets)
			if full.Total != tc.total {
				t.Fatalf("the full answer counts %d, want %d", full.Total, tc.total)
			}
			if total := list(CountTotal); asJSON(t, total.Rows) != asJSON(t, full.Rows) || total.Total != full.Total || len(total.Facets) != 0 {
				t.Errorf("total: %d rows of %d, facets %v; want %d rows of %d", len(total.Rows), total.Total, total.Facets, len(full.Rows), full.Total)
			}
			if named := list("facets"); asJSON(t, named) != asJSON(t, full) {
				t.Errorf("facets by name: %s, want %s", asJSON(t, named), asJSON(t, full))
			}
			if none := list(CountNone); asJSON(t, none.Rows) != asJSON(t, full.Rows) || none.Total != 0 || len(none.Facets) != 0 {
				t.Errorf("none: %s, total %d, facets %v; want %s", asJSON(t, none.Rows), none.Total, none.Facets, asJSON(t, full.Rows))
			}
			if only := list(CountOnly); only.Total != full.Total || len(only.Rows) != 0 || len(only.Facets) != 0 {
				t.Errorf("only: %d rows of %d, facets %v; want none of %d", len(only.Rows), only.Total, only.Facets, full.Total)
			}
		})
	}
}

func TestListOfNothingIngested(t *testing.T) {
	s, ctx := liveStore(t)
	id := uuid.NewString()
	logged := scanWarnings(t)
	for _, mode := range []CountMode{CountFacets, CountTotal, CountOnly, CountNone} {
		for _, q := range []ListQuery{{Counts: mode}, {Counts: mode, SearchMode: "content", Search: "fattura"}} {
			got, err := s.List(ctx, id, q)
			if err != nil || got.Total != 0 || got.Rows == nil || len(got.Rows) != 0 {
				t.Errorf("%q %+v: %d rows of %d, err %v", mode, q, len(got.Rows), got.Total, err)
			}
		}
	}
	if logged.Len() > 0 {
		t.Errorf("an empty library was logged: %s", logged)
	}
}
