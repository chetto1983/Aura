package docfields

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// A side that finds nothing leaves the other: only a search of the text alone is over when the text
// holds nothing.
func TestASearchAsksTheNameAndTheTextAsOneColumn(t *testing.T) {
	const name = "file_name.toLowerCase().indexOf(:search) > -1"
	for _, tc := range []struct {
		mode, search, want string
		readsText          bool
	}{
		{"", "Zefiro", "if((" + name + " OR source_key IN :content_keys), true, false) = true", true},
		{"name", "Zefiro", name, false},
		{"content", "Zefiro", "1 = 0", true},
		{"", "   ", "1 = 1", false},
	} {
		s, _, asked := statementsOf(t)
		sc, err := s.libraryScope(context.Background(), "id", ListQuery{Search: tc.search, SearchMode: tc.mode, FileType: "all"})
		if err != nil {
			t.Fatal(err)
		}
		if where := strings.TrimPrefix(sc.where, "1 = 1 AND "); where != tc.want {
			t.Errorf("%q in mode %q asks %q, want %q", tc.search, tc.mode, sc.where, tc.want)
		}
		if got := slices.Contains(asked(), contentHitsStatement); got != tc.readsText || (sc.hits != nil) != tc.readsText {
			t.Errorf("%q in mode %q: the text was read %v, hits %v; want %v", tc.search, tc.mode, got, sc.hits, tc.readsText)
		}
	}
}

// Off its page a document is found by its place in the order. As ORs in the WHERE, by the documents' date,
// that took 4 to 11 s on 20,000 documents, and 0.3 to 0.6 s as a value (measured 2026-12-30 on 26.12.1).
func TestADocumentsPlaceIsAskedAsOneColumn(t *testing.T) {
	_, c, asked := statementsOf(t)
	n, err := neighborsByPlace(context.Background(), c, "1 = 1", map[string]any{}, "df_date", true, "d")
	if err != nil || n.Position == nil || *n.Position != 1 {
		t.Fatalf("the place = %+v, %v", n, err)
	}
	if len(asked()) != 4 {
		t.Fatalf("asked %q", asked())
	}
	for _, statement := range asked()[1:] {
		if !strings.Contains(statement, "WHERE 1 = 1 AND if((") || !strings.Contains(statement, "), true, false) = true") {
			t.Errorf("asked %q", statement)
		}
	}
}
