//go:build arcadedb_integration

package arcadedb_test

import (
	"context"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// The phrase as the engine reads it from 26.12.1 on: its words in order and adjacent. Through
// 26.11.1 it matched them in any order and at any distance
// (docs/superpowers/verification/2026-12-10-arcadedb-26-12-1-phase-a.md, "Phrase semantics").

// phraseMatches is what the engine's own phrase query returns from index, sorted by key.
func phraseMatches(t *testing.T, client *arcadedb.Client, typeName, property, key, phrase string) []string {
	t.Helper()
	rows, err := client.Query(context.Background(), "SELECT "+key+", "+property+" FROM "+typeName+
		" WHERE SEARCH_INDEX('"+typeName+"["+property+"]', :q) = true", map[string]any{"q": `"` + phrase + `"`})
	if err != nil {
		t.Fatalf("SEARCH_INDEX %s %q: %v", typeName, phrase, err)
	}
	matches := make([]string, 0, len(rows))
	for _, row := range rows {
		matches = append(matches, row[key].(string))
	}
	slices.Sort(matches)
	return matches
}

func TestExactTermsMatchThePhraseAsWritten(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	ctx := context.Background()
	passage := func(id, text string) liveDocument {
		return liveDocument{id: id, fileName: id + ".txt", words: id + " txt", card: id + ".txt — text file.", content: text,
			passages: []livePassage{{text: text, vector: []float64{0, 1, 0}, space: liveSpace}}}
	}
	seedLibrary(t, client, liveSchema, []liveDocument{
		passage("doc_order", "the pump feeds water to the tank"),
		passage("doc_upper", "PUMP FEEDS water"),
		passage("doc_reversed", "water feeds pump at night"),
		passage("doc_gap", "the pump quickly feeds water"),
		passage("doc_stemmed", "pumps feeding water"),
	})

	_, index := liveRetriever(t, client)

	t.Run("StandardAnalyzer, the documents' index", func(t *testing.T) {
		for phrase, want := range map[string][]string{
			"pump feeds": {"doc_order", "doc_upper"},
			"feeds pump": {"doc_reversed"},
		} {
			if got := phraseMatches(t, client, "Passage", "text", "search_document_id", phrase); !slices.Equal(got, want) {
				t.Errorf("engine on %q = %v, want %v: the words in order and adjacent", phrase, got, want)
			}
			// The Go check agrees with the engine here: it keeps every passage the engine found.
			hits, err := index.ExactTermDocuments(ctx, arcadedb.CandidateFilter{IdentityID: liveIdentity, Limit: 10},
				arcadedb.QueryExactTerms(`"`+phrase+`"`))
			if err != nil {
				t.Fatalf("ExactTermDocuments(%q): %v", phrase, err)
			}
			var kept []string
			for _, p := range hits.Passages {
				kept = append(kept, p.SearchDocumentID)
			}
			slices.Sort(kept)
			if !slices.Equal(kept, want) {
				t.Errorf("ExactTermDocuments(%q) = %v, want the engine's %v", phrase, kept, want)
			}
		}
	})

	// Memory's indexes use EnglishAnalyzer, which still stems inside a phrase and leaves a stop
	// word as a hole any stop word fills. The engine returns those records; ExactTerm.CarriedBy
	// drops them, which is why the Go check stays.
	t.Run("EnglishAnalyzer, memory's indexes", func(t *testing.T) {
		for _, statement := range []string{
			"CREATE DOCUMENT TYPE PhraseEnglish IF NOT EXISTS",
			"CREATE PROPERTY PhraseEnglish.statement IF NOT EXISTS STRING",
			"CREATE INDEX IF NOT EXISTS ON PhraseEnglish (statement) FULL_TEXT " +
				"METADATA {analyzer:'org.apache.lucene.analysis.en.EnglishAnalyzer'}",
		} {
			if _, err := client.Command(ctx, statement, nil); err != nil {
				t.Fatalf("%s: %v", statement, err)
			}
		}
		for _, text := range []string{"pump feeds water", "pumps feeding water", "water feeds pump",
			"machine of learning", "machine the learning", "machine learning"} {
			if _, err := client.Command(ctx, "INSERT INTO PhraseEnglish SET statement = :s", map[string]any{"s": text}); err != nil {
				t.Fatalf("insert %q: %v", text, err)
			}
		}
		for phrase, want := range map[string]struct{ engine, carriers []string }{
			"pump feeds":          {engine: []string{"pump feeds water", "pumps feeding water"}, carriers: []string{"pump feeds water"}},
			"machine of learning": {engine: []string{"machine of learning", "machine the learning"}, carriers: []string{"machine of learning"}},
		} {
			engine := phraseMatches(t, client, "PhraseEnglish", "statement", "statement", phrase)
			if !slices.Equal(engine, want.engine) {
				t.Errorf("engine on %q = %v, want %v", phrase, engine, want.engine)
			}
			term := arcadedb.QueryExactTerms(`"` + phrase + `"`)[0]
			carriers := slices.DeleteFunc(slices.Clone(engine), func(text string) bool { return !term.CarriedBy(text) })
			if !slices.Equal(carriers, want.carriers) {
				t.Errorf("Go check on %q kept %v, want %v", phrase, carriers, want.carriers)
			}
		}
	})
}
