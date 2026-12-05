//go:build arcadedb_integration

package arcadedb_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// similarLibrary is a pump manual, its byte-for-byte copy, a related maintenance sheet, three
// other pump documents and an unrelated recipe. More Like This keeps only terms the source repeats
// (minTermFreq 2) and that at least five passages hold (minDocFreq 5), so "pompa" and
// "guarnizione" are in every pump text.
func similarLibrary() []liveDocument {
	pump := "Manuale pompa idraulica: sostituire la guarnizione della pompa, controllare la guarnizione e la pressione."
	doc := func(id, name, content string, vector []float64, texts ...string) liveDocument {
		d := liveDocument{id: id, fileName: name, words: name, card: name, content: content}
		for _, text := range texts {
			d.passages = append(d.passages, livePassage{text: text, vector: vector, space: liveSpace})
		}
		return d
	}
	return []liveDocument{
		doc("doc_pump", "pompa.pdf", pump, []float64{1, 0, 0}, pump),
		doc("doc_pump_copy", "pompa copia.pdf", pump, []float64{1, 0, 0}, pump),
		doc("doc_sheet", "scheda.pdf", "scheda", []float64{0.95, 0.05, 0}, "Scheda manutenzione: guarnizione della pompa da sostituire ogni anno."),
		doc("doc_other1", "ordine.pdf", "ordine", []float64{0.5, 0.5, 0}, "Ordine ricambi: una pompa e una guarnizione."),
		doc("doc_other2", "fattura.pdf", "fattura", []float64{0.4, 0.6, 0}, "Fattura per la pompa e la guarnizione."),
		doc("doc_other3", "verbale.pdf", "verbale", []float64{0.3, 0.7, 0}, "Verbale: la pompa perdeva dalla guarnizione."),
		doc("doc_recipe", "torta.pdf", "torta", []float64{0, 1, 0}, "Ricetta della torta al cioccolato con burro e zucchero."),
	}
}

func TestSimilarDocumentsExcludesItselfAndItsDuplicates(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	seedLibrary(t, client, liveSchema, similarLibrary())
	for _, legs := range []arcadedb.SimilarLegs{arcadedb.SimilarDense, arcadedb.SimilarLexical} {
		result, err := client.SimilarDocuments(context.Background(), "doc_pump", 10, legs)
		if err != nil {
			t.Fatalf("%s: %v", legs, err)
		}
		if result.Legs != legs || len(result.DocumentIDs) == 0 {
			t.Fatalf("%s: answered %+v", legs, result)
		}
		for _, excluded := range []string{"doc_pump", "doc_pump_copy"} {
			if slices.Contains(result.DocumentIDs, excluded) {
				t.Fatalf("%s returned %s: %v", legs, excluded, result.DocumentIDs)
			}
		}
		if legs == arcadedb.SimilarDense && result.DocumentIDs[0] != "doc_sheet" {
			t.Fatalf("dense ranking %v, want the maintenance sheet first", result.DocumentIDs)
		}
	}
}

func TestSimilarDocumentsBoundsTheSourcePassagesTo25(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	library := similarLibrary()
	long := liveDocument{id: "doc_long", fileName: "lungo.pdf", words: "lungo", card: "lungo", content: "lungo"}
	for i := range 30 {
		long.passages = append(long.passages, livePassage{
			text:   fmt.Sprintf("Capitolo %d: la pompa e la guarnizione, ancora la pompa e la guarnizione.", i),
			vector: []float64{1, 0, 0}, space: liveSpace,
		})
	}
	seedLibrary(t, client, liveSchema, append(library, long))
	for _, legs := range []arcadedb.SimilarLegs{arcadedb.SimilarLexical, arcadedb.SimilarDense} {
		result, err := client.SimilarDocuments(context.Background(), "doc_long", 10, legs)
		if err != nil {
			t.Fatalf("%s over 30 passages: %v", legs, err)
		}
		if len(result.DocumentIDs) == 0 || slices.Contains(result.DocumentIDs, "doc_long") {
			t.Fatalf("%s: %v, want others and never itself", legs, result.DocumentIDs)
		}
	}
}

func TestSimilarDocumentsWithoutEmbeddingsFallsBackToLexical(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	library := similarLibrary()
	library[0].passages[0].vector, library[0].passages[0].space = nil, ""
	seedLibrary(t, client, liveSchema, library)
	result, err := client.SimilarDocuments(context.Background(), "doc_pump", 10, arcadedb.SimilarDense)
	if err != nil {
		t.Fatal(err)
	}
	if result.Legs != arcadedb.SimilarLexical || !slices.Contains(result.DocumentIDs, "doc_sheet") {
		t.Fatalf("a document with no vector answered %+v, want the lexical leg naming itself", result)
	}
	if slices.Contains(result.DocumentIDs, "doc_recipe") {
		t.Fatalf("the lexical leg returned the unrelated recipe: %v", result.DocumentIDs)
	}
}

func TestSimilarDocumentsOfAnUnknownDocumentIsEmpty(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	seedLibrary(t, client, liveSchema, similarLibrary())
	result, err := client.SimilarDocuments(context.Background(), "doc_missing", 10, arcadedb.SimilarDense)
	if err != nil || len(result.DocumentIDs) != 0 {
		t.Fatalf("unknown document: %+v, %v", result, err)
	}
	if _, err := client.SimilarDocuments(context.Background(), "doc_pump", 0, arcadedb.SimilarDense); err == nil {
		t.Fatal("a zero limit was accepted")
	}
}
