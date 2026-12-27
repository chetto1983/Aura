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
		// Variation selectors and fillers draw nothing and can spell bytes; U+FE0F gives an emoji its colour.
		"ok\ufe01\U000e0141\u3164\u034f, ❤\ufe0f": "ok, ❤\ufe0f",
	} {
		if got := OneLine(in); got != want {
			t.Errorf("OneLine(%q) = %q, want %q", in, got, want)
		}
	}
}
