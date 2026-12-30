//go:build arcadedb_integration

package docfields

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// assertOneSet asks the same search of the page in every order and count, of the selection and of the
// neighbours, and compares each with want, the keys in order of name.
func assertOneSet(t *testing.T, s *Store, id string, q ListQuery, want []string) {
	t.Helper()
	ctx := t.Context()
	for _, sort := range []string{"file_name", "-file_name", "indexed_at", "-indexed_at", "document_date", "-document_date"} {
		q.Sort, q.Offset = sort, 0
		for _, mode := range []CountMode{CountFacets, CountTotal, CountOnly, CountNone} {
			q.Counts = mode
			r, err := s.List(ctx, id, q)
			if err != nil {
				t.Fatalf("%q by %s, counts %q: %v", q.Search, sort, mode, err)
			}
			if got := slices.Sorted(slices.Values(keysOf(r.Rows))); mode != CountOnly && !slices.Equal(got, want) {
				t.Errorf("%q by %s, counts %q: rows %v, want %v", q.Search, sort, mode, got, want)
			}
			if mode != CountNone && r.Total != len(want) {
				t.Errorf("%q by %s, counts %q: total %d, want %d", q.Search, sort, mode, r.Total, len(want))
			}
			if mode == CountFacets && r.Facets["unassigned"]["type"] != len(want) {
				t.Errorf("%q by %s: %d without a type in the filters, want %d", q.Search, sort, r.Facets["unassigned"]["type"], len(want))
			}
		}
		q.Counts = CountNone
		listed, err := s.List(ctx, id, q)
		if err != nil {
			t.Fatal(err)
		}
		q.Offset = 40 // a page none of them is on: each is found by its own place
		for i, row := range listed.Rows {
			n, err := s.Neighbors(ctx, id, row.ID, q)
			if err != nil {
				t.Fatal(err)
			}
			beside := func(at int) string {
				if at < 0 || at >= len(listed.Rows) {
					return ""
				}
				return listed.Rows[at].ID
			}
			if n.Position == nil || *n.Position != i || n.Previous != beside(i-1) || n.Next != beside(i+1) {
				t.Errorf("%q by %s: neighbours of %s = %+v, want position %d between %q and %q", q.Search, sort, row.ID, n, i, beside(i-1), beside(i+1))
			}
		}
	}
	ids, err := s.Select(ctx, id, q, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs := make([]string, 0, len(want))
	for _, key := range want {
		wantIDs = append(wantIDs, docID(key))
	}
	slices.Sort(wantIDs)
	if !slices.Equal(ids, wantIDs) {
		t.Errorf("%q selects %v, want %v", q.Search, ids, wantIDs)
	}
}

func TestTheSearchLooksInTheNameAndInTheText(t *testing.T) {
	logged := scanWarnings(t)
	s, ctx, id, c := contentLibrary(t)
	const (
		named, writes, both = "chat/Zefiro 12.pdf", "chat/ordine.pdf", "chat/zefiro ordine.pdf"
		percent, underscore = "chat/sconto 50%.pdf", "chat/a_b.pdf"
		quoted, slashed     = `chat/tubo 5" dn.pdf`, `chat/c\d.pdf`
	)
	everything := []string{named, writes, both, percent, underscore, quoted, slashed, "chat/axb.pdf", "chat/sconto 50 euro.pdf", "chat/cd.pdf"}
	texts := map[string]string{
		named:  "fornitura di quadri elettrici",
		writes: "consegna presso ZEFIRO impianti di Pordenone",
		both:   "la ditta Zefiro impianti conferma",
	}
	for i, key := range everything {
		text := texts[key]
		if text == "" {
			text = "niente da dire"
		}
		indexDocument(t, c, key, "2026-12-30 10:0"+string(rune('0'+i))+":00.000", text)
	}
	slices.Sort(everything)
	if _, err := s.List(ctx, id, ListQuery{}); err != nil { // makes the indexes
		t.Fatal(err)
	}
	waitForIndexes(t, c)
	for search, want := range map[string][]string{
		"zefiro":          {named, writes, both},
		"  ZEFIRO ":       {named, writes, both},
		"zefiro impianti": {writes, both},
		"quadri":          {named},
		"zefiro 12":       {named}, // in no text
		"pordenone":       {writes},
		"scirocco":        {},
		"   ":             everything,
		"%":               {percent},
		"_":               {underscore},
		"a_b":             {underscore},
		`"`:               {quoted},
		`5" dn`:           {quoted},
		`\`:               {slashed},
		`c\d`:             {slashed},
		"?":               {},
		`zefiro" OR *:*`:  {},
		`' OR 1 = 1 --`:   {},
		strings.Repeat(`zefiro %_"\`, 16384/len(`zefiro %_"\`)): {},
	} {
		assertOneSet(t, s, id, ListQuery{Search: search}, slices.Sorted(slices.Values(want)))
	}

	r, err := s.List(ctx, id, ListQuery{Search: "zefiro", Sort: "file_name"})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range r.Rows {
		if holds := strings.Contains(strings.ToLower(texts[row.SourceKey]), "zefiro"); (row.Match != nil) != holds || holds && row.Match.Text != texts[row.SourceKey] {
			t.Errorf("%s: match %+v, its text %q", row.SourceKey, row.Match, texts[row.SourceKey])
		}
	}
	for mode, want := range map[string][]string{"name": {named, both}, "content": {writes, both}} {
		assertOneSet(t, s, id, ListQuery{Search: "zefiro", SearchMode: mode}, slices.Sorted(slices.Values(want)))
	}
	// The other filters narrow both sides.
	assertOneSet(t, s, id, ListQuery{Search: "zefiro", SourceKeys: []string{named, percent}, Unassigned: []string{"type"}}, []string{named})
	assertOneSet(t, s, id, ListQuery{Search: "zefiro", FileType: "image"}, []string{})
	// Another identity's library holds nothing yet: not even the type of its documents.
	assertOneSet(t, s, uuid.NewString(), ListQuery{Search: "zefiro"}, []string{})
	if logged.Len() > 0 {
		t.Errorf("a search was counted by scan: %s", logged)
	}
}
