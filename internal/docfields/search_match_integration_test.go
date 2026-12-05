//go:build arcadedb_integration

package docfields

import (
	"testing"
)

func TestContentSearchRowsCarryTheirBestPassage(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	for _, q := range []string{"CREATE PROPERTY Passage.text STRING", "CREATE INDEX ON Passage (text) FULL_TEXT"} {
		if _, err := c.Command(ctx, q, nil); err != nil {
			t.Fatal(err)
		}
	}
	indexDocument(t, c, "chat/capitolato.pdf", "2026-12-05 10:00:00.000", "Capitolato tecnico di fornitura")
	indexDocument(t, c, "chat/ordine.pdf", "2026-12-05 11:00:00.000", "Ordine con penale giornaliera citata una volta")
	for _, p := range []struct {
		ordinal    int
		text       string
		start, end any
	}{
		{1, "Art. 4 Penali: per ogni giorno di ritardo si applica una penale giornaliera dello 0.3%; la penale giornaliera ha un massimale.", 120, 240},
		// BM25 weighs a match by the passage's length: the long annex scores below the clause.
		{2, "Allegato A: tabella delle milestone di consegna, collaudo in fabbrica, collaudo in sito, " +
			"avviamento, formazione del personale, documentazione, ricambi e assistenza, con la penale giornaliera " +
			"di ciascuna, il massimale, le date previste, le date effettive, i referenti e le note di verbale.", nil, nil},
	} {
		if _, err := c.Command(ctx, "INSERT INTO Passage SET source_key = 'chat/capitolato.pdf', ordinal = :o, text = :t, char_start = :s, char_end = :e",
			map[string]any{"o": p.ordinal, "t": p.text, "s": p.start, "e": p.end}); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.List(ctx, id, ListQuery{Search: "penale giornaliera", SearchMode: "content", Sort: "file_name"})
	if err != nil {
		t.Fatal(err)
	}
	matches := map[string]*PassageMatch{}
	for _, row := range r.Rows {
		matches[row.SourceKey] = row.Match
	}
	best := matches["chat/capitolato.pdf"]
	if best == nil || best.Locator != "chars=120-240" || best.Text[:13] != "Art. 4 Penali" {
		t.Fatalf("capitolato's match = %+v, want the passage that says it twice, by its characters", best)
	}
	if other := matches["chat/ordine.pdf"]; other == nil || other.Text != "Ordine con penale giornaliera citata una volta" || other.Locator != "ordinal=0" {
		t.Fatalf("ordine's match = %+v, want its one passage by ordinal", other)
	}
	if len(r.Rows) != 2 {
		t.Fatalf("rows = %v", keysOf(r.Rows))
	}
}

func TestNameSearchRowsCarryNoMatch(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	indexDocument(t, c, "chat/penale.pdf", "2026-12-05 10:00:00.000", "penale giornaliera")
	for _, q := range []ListQuery{{Search: "penale", SearchMode: "name"}, {}} {
		r, err := s.List(ctx, id, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Rows) != 1 || r.Rows[0].Match != nil {
			t.Fatalf("%+v: rows %+v, want one without a match", q, r.Rows)
		}
	}
}
