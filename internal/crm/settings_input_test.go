package crm

import (
	"strings"
	"testing"
)

// Whatever the page offers is taken, and the retired currencies only the route sets; no code that is
// nobody's money.
func TestTheCurrenciesAFieldTakes(t *testing.T) {
	refused := func(code string) bool {
		change := ParseFieldChange(map[string]any{"currency": code})
		return change.wrong.err() != nil
	}
	for line := range strings.Lines(currencyTable) {
		if code, _, _ := strings.Cut(line, "\t"); refused(code) {
			t.Errorf("%s is offered and refused", code)
		}
	}
	for _, code := range []string{"SUR", "ITL"} {
		if refused(code) {
			t.Errorf("%s is retired and refused", code)
		}
	}
	for _, code := range []string{"XXX", "XTS", "XXZ", "eur", "EURO", "", "EUR\tx"} {
		if !refused(code) {
			t.Errorf("%q is taken", code)
		}
	}
}

// A refusal about one option names it.
func TestARefusedOptionIsNamed(t *testing.T) {
	kept := func(member string, value any) map[string]any {
		return map[string]any{"id": "01aaaaaaaaaaaaaaaaaaaaaaaa", "was": "Nord", "name": "Nord", member: value}
	}
	for want, option := range map[string]map[string]any{
		`il colore di "Nord"`:              kept("color", "#000000"),
		`la descrizione di "Nord" deve`:    kept("description", 12),
		`la descrizione di "Nord" può`:     kept("description", strings.Repeat("d", descriptionLimit+1)),
		`il nome di "Nord" non può essere`: kept("name", "  "),
		`il nome di "Nord" deve`:           kept("name", 12),
		`il nome di "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb…" non può`: {"name": strings.Repeat("b", nameLimit+1)},
		`il nome di un'opzione non può essere vuoto`:                                         {"name": ""},
	} {
		change := ParseOptionsChange(map[string]any{"options": []any{option}, "removed": []any{}})
		if err := change.wrong.err(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %s", err, want)
		}
	}
}
