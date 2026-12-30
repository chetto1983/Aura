package arcadedb

import (
	"slices"
	"testing"
)

func TestTheWordsAFileIsAskedBy(t *testing.T) {
	t.Parallel()
	for query, want := range map[string][]string{
		"quanto è il totale della fattura 4471?": {"totale", "fattura", "4471"},
		"il cedolino del 12/2026":                {"cedolino"},
		"contratto 1998":                         {"contratto"},
		"ordine 2150":                            {"ordine", "2150"},
		"2026":                                   {"2026"},
		"4471 del 2026":                          {"4471"},
		"il 12 2026":                             {"12", "2026"},
	} {
		if got := wordsAsked(query); !slices.Equal(got, want) {
			t.Errorf("%q is asked by %q, want %q", query, got, want)
		}
	}
}

// A ranked search reads why a file cannot be read with its card; a row written before the
// column existed has none.
func TestADocumentCardCarriesWhyItsFileCannotBeRead(t *testing.T) {
	t.Parallel()
	row := documentCardFixture("doc_a", "chiusa.pdf", "")
	for _, want := range []string{"", "password"} {
		if want != "" {
			row["unreadable"] = want
		}
		card, err := decodeDocumentCard(row)
		if err != nil || card.Unreadable != want {
			t.Fatalf("unreadable = %q, %v; want %q", card.Unreadable, err, want)
		}
	}
}
