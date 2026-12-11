//go:build arcadedb_integration

package docfields

import (
	"slices"
	"testing"
)

// The library's content search sends the search as one phrase (lucenePhrase) and has no Go check
// after it, so its answer is the engine's: from 26.12.1 on, the words in order and adjacent. Through
// 26.11.1 a document holding them in any order, at any distance, was listed too
// (docs/superpowers/verification/2026-12-10-arcadedb-26-12-1-phase-a.md, "Phrase semantics").
func TestLibraryContentSearchMatchesThePhraseAsWritten(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	for _, q := range []string{
		"CREATE PROPERTY Passage.text STRING",
		// The analyzer the ingest pins on Passage.text (services/ingest/arcade.py).
		"CREATE INDEX ON Passage (text) FULL_TEXT METADATA {analyzer:'org.apache.lucene.analysis.standard.StandardAnalyzer'}",
	} {
		if _, err := c.Command(ctx, q, nil); err != nil {
			t.Fatal(err)
		}
	}
	indexDocument(t, c, "chat/order.txt", "2026-12-10 10:00:00.000", "the pump feeds water to the tank")
	indexDocument(t, c, "chat/reversed.txt", "2026-12-10 10:01:00.000", "water feeds pump at night")
	indexDocument(t, c, "chat/gap.txt", "2026-12-10 10:02:00.000", "the pump quickly feeds water")
	for search, want := range map[string][]string{
		"pump feeds":         {"chat/order.txt"},
		"feeds pump":         {"chat/reversed.txt"},
		"pump quickly feeds": {"chat/gap.txt"},
	} {
		r, err := s.List(ctx, id, ListQuery{Search: search, SearchMode: "content", Sort: "file_name"})
		if err != nil {
			t.Fatal(err)
		}
		if got := keysOf(r.Rows); !slices.Equal(got, want) {
			t.Errorf("content search %q = %v, want %v: the words in order and adjacent", search, got, want)
		}
	}
}
