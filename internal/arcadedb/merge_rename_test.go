package arcadedb

import "testing"

// A merge rewrites the duplicate's name inside each statement it moves. Measured 2026-12-12
// (verification/2026-12-12-memory-tidy-task1-skill-model-in-the-loop.md): folding "Acme" onto
// "ACME S.p.A." turned "Marco lavora presso Acme." into "…ACME S.p.A..". A fold onto a longer
// form is the memory tidy's own pass, so the rewrite must also leave the survivor's name alone
// where a statement already says it, and never rename inside a longer word.
func TestRenameInStatement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, statement, source, target, want string
	}{
		{"plain", "M. Bellini specialises in fraud.", "M. Bellini", "Marta Bellini", "Marta Bellini specialises in fraud."},
		{"target ends a sentence", "Marco lavora presso Acme.", "Acme", "ACME S.p.A.", "Marco lavora presso ACME S.p.A."},
		{"target ends with a dot mid-sentence", "Acme, a firm.", "Acme", "ACME S.p.A.", "ACME S.p.A., a firm."},
		{"source at the end without a dot", "Marco lavora presso Acme", "Acme", "ACME S.p.A.", "Marco lavora presso ACME S.p.A."},
		{"a dot kept when the target has none", "Lavora presso Acme.", "Acme", "Acme Corp", "Lavora presso Acme Corp."},
		{"survivor already named", "Giulia Rossi è la moglie di Marco.", "Giulia", "Giulia Rossi", "Giulia Rossi è la moglie di Marco."},
		{"both forms in one statement", "Giulia, cioè Giulia Rossi, e Giulia.", "Giulia", "Giulia Rossi", "Giulia Rossi, cioè Giulia Rossi, e Giulia Rossi."},
		{"inside a longer word", "Acmeville is near Acme.", "Acme", "ACME S.p.A.", "Acmeville is near ACME S.p.A."},
		{"inside a word with an accented letter", "Lucà and Luc.", "Luc", "Luca", "Lucà and Luca."},
		{"after a letter", "XAcme and Acme", "Acme", "Acme Ltd", "XAcme and Acme Ltd"},
		{"survivor shorter than the duplicate", "Giulia Rossi è qui.", "Giulia Rossi", "Giulia", "Giulia è qui."},
		{"no occurrence", "Nothing here.", "Acme", "ACME S.p.A.", "Nothing here."},
		{"empty source", "Acme.", "", "ACME", "Acme."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := renameInStatement(tc.statement, tc.source, tc.target); got != tc.want {
				t.Fatalf("renameInStatement(%q, %q, %q) = %q, want %q", tc.statement, tc.source, tc.target, got, tc.want)
			}
		})
	}
}
