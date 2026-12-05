//go:build arcadedb_integration

package docfields

import (
	"slices"
	"testing"
)

// The library's passages carry no vector, so the lexical leg answers, and says so. More Like
// This keeps terms the source repeats and at least five passages hold, so every pump text shares
// "pompa" and "guarnizione".
func TestSimilarNamesTheOtherDocumentsButNotTheCopies(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	for _, ddl := range []string{
		"CREATE PROPERTY Passage.text IF NOT EXISTS STRING",
		"CREATE INDEX IF NOT EXISTS ON Passage (text) FULL_TEXT",
	} {
		if _, err := c.Command(ctx, ddl, nil); err != nil {
			t.Fatal(err)
		}
	}
	pump := "pompa guarnizione: sostituire la guarnizione della pompa"
	for key, text := range map[string]string{
		"chat/pompa.pdf": pump, "uploads/pompa copia.pdf": pump,
		"chat/scheda.pdf": "scheda della pompa e della guarnizione", "chat/ordine.pdf": "ordine di una pompa e una guarnizione",
		"chat/fattura.pdf": "fattura pompa guarnizione", "chat/verbale.pdf": "verbale pompa guarnizione",
		"chat/torta.pdf": "ricetta della torta al cioccolato",
	} {
		indexDocument(t, c, key, "2026-12-05 10:00:00.000", text)
		// indexDocument's passages name only their source; the similar legs read the document id.
		if _, err := c.Command(ctx, "UPDATE Passage SET search_document_id = :id, ordinal = 0 WHERE source_key = :k",
			map[string]any{"id": docID(key), "k": key}); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"chat/pompa.pdf", "uploads/pompa copia.pdf"} {
		if _, err := c.Command(ctx, "UPDATE IndexedDocument SET raw_sha256 = 'ddd4' WHERE source_key = :k",
			map[string]any{"k": key}); err != nil {
			t.Fatal(err)
		}
	}
	similar, err := s.Similar(ctx, id, docID("chat/pompa.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, doc := range similar.Documents {
		names = append(names, doc.FileName)
		if doc.ID != docID(doc.FileName) {
			t.Fatalf("%s carries id %s", doc.FileName, doc.ID)
		}
	}
	if similar.Legs != "lexical" || !slices.Contains(names, "chat/scheda.pdf") {
		t.Fatalf("similar = %+v, want the lexical leg naming the sheet", similar)
	}
	for _, never := range []string{"chat/pompa.pdf", "uploads/pompa copia.pdf", "chat/torta.pdf"} {
		if slices.Contains(names, never) {
			t.Fatalf("similar named %s: %v", never, names)
		}
	}
	empty, err := s.Similar(ctx, id, "doc_missing")
	if err != nil || empty.Documents == nil || len(empty.Documents) != 0 {
		t.Fatalf("a missing document = %+v, %v; want an empty list", empty, err)
	}
}
