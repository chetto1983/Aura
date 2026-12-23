package utf8cut

import "testing"

func TestOneLine(t *testing.T) {
	for in, want := range map[string]string{
		"":                              "",
		" due\r\n\t righe\u2028 e tre ": "due righe e tre",
		"Conto \u202egpj.exe\u2066\u200b ok\u0007": "Conto gpj.exe ok",
		"\u200b\u202e\n":    "",
		"R&D <\"bozza\"> 🙂": "R&D <\"bozza\"> 🙂",
		"a\u0085b\u00a0c":   "a b c",
	} {
		if got := OneLine(in); got != want {
			t.Errorf("OneLine(%q) = %q, want %q", in, got, want)
		}
	}
}
