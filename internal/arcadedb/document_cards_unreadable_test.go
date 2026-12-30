package arcadedb

import "testing"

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
