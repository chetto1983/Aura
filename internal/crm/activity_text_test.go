package crm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFormattedTextIsReadAsWords(t *testing.T) {
	t.Parallel()
	for formatted, want := range map[string]string{
		"<p>Ancora <strong>niente</strong></p>":                       "Ancora niente",
		"<h2>Chi sono</h2><ul><li>quadri</li><li>cavi</li></ul>":      "Chi sono quadri cavi",
		`<p>a<br>b</p><p>Città &amp; D&#039;Amico</p>`:                "a b Città & D'Amico",
		`<p>x<img src=x onerror="alert(1)"><script>alert(2)</script>`: "x",
		"<table><tbody><tr><th>a</th><th>b</th></tr></tbody></table>": "a b",
		`<ul data-type="taskList"><li data-checked="false"><label><input type="checkbox"><span></span></label><div><p>prezzo</p></div></li>` +
			`<li data-checked="true"><label><input type="checkbox" checked><span></span></label><div><p>sconto</p></div></li></ul>`: "[ ] prezzo [x] sconto",
		"</script><p>y</p><scr": "y",
	} {
		got := strings.Join(strings.Fields(plainText(formatted)), " ")
		if got != want {
			t.Errorf("%s: %q, want %q", formatted, got, want)
		}
	}
}

func TestALongValueIsShortenedByItsWidth(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ text, want string }{
		{strings.Repeat("a", 500), strings.Repeat("a", 500)},
		{strings.Repeat("a", 501), strings.Repeat("a", 500) + "… (shortened)"},
		{strings.Repeat("😀", 250), strings.Repeat("😀", 250)},
		{strings.Repeat("😀", 251), strings.Repeat("😀", 250) + "… (shortened)"},
		// A wide letter that would cross the edge is left out whole, and no space stays before the mark.
		{strings.Repeat("a", 498) + " 漢", strings.Repeat("a", 498) + "… (shortened)"},
	} {
		if got := shortened(c.text); got != c.want {
			t.Errorf("%d letters: %q", len([]rune(c.text)), got[len(got)-min(len(got), 40):])
		}
	}
}

func TestAChangeIsReadAsAPersonDoes(t *testing.T) {
	t.Parallel()
	said := func(kind, logged string) *string {
		t.Helper()
		var change loggedChange
		if err := json.Unmarshal([]byte(logged), &change); err != nil {
			t.Fatal(err)
		}
		change.Type = kind
		return change.read().New
	}
	for _, c := range []struct{ kind, logged, want string }{
		{"text", `{"new":{"value":null,"label":"—"}}`, "<nil>"},
		{"text", `{"new":{"value":"—","label":"—"}}`, "—"},
		{"text", `{"new":{"value":"Yes","label":"Yes"}}`, "Yes"},
		{"toggle", `{"new":{"value":true,"label":"Yes"}}`, "Sì"},
		{"checkbox", `{"new":{"value":false,"label":"No"}}`, "No"},
		{"textarea", `{"new":{"value":"a\nb","label":"a\nb"}}`, "a b"},
		{"number", `{"new":{"value":1,"label":1}}`, "<nil>"},
		{"text", `{}`, "<nil>"},
		{"select", `{"new":{"value":"01zzzzzzzzzzzzzzzzzzzzzzzz","label":"01zzzzzzzzzzzzzzzzzzzzzzzz"}}`, "Opzione eliminata"},
		{"multi-select", `{"new":{"value":[],"label":"Nord, 01zzzzzzzzzzzzzzzzzzzzzzzz"}}`, "Nord, Opzione eliminata"},
		{"text", `{"new":{"value":"01zzzzzzzzzzzzzzzzzzzzzzzz","label":"01zzzzzzzzzzzzzzzzzzzzzzzz"}}`, "01zzzzzzzzzzzzzzzzzzzzzzzz"},
	} {
		got := "<nil>"
		if value := said(c.kind, c.logged); value != nil {
			got = *value
		}
		if got != c.want {
			t.Errorf("%s %s: %q, want %q", c.kind, c.logged, got, c.want)
		}
	}
}

// A value that reads as nothing is no value, before and after: the page says so in words.
func TestAValueThatReadsAsNothingIsNone(t *testing.T) {
	t.Parallel()
	for kind, logged := range map[string]string{
		richType:       `{"value":"<p> </p><p><br></p>","label":"<p> </p><p><br></p>"}`,
		"multi-select": `{"value":[],"label":""}`,
		"text":         `{"value":"  \n ","label":"  \n "}`,
	} {
		var change loggedChange
		if err := json.Unmarshal([]byte(`{"old":`+logged+`,"new":`+logged+`}`), &change); err != nil {
			t.Fatal(err)
		}
		change.Type = kind
		if read := change.read(); read.Old != nil || read.New != nil {
			t.Errorf("%s %s: old %v, new %v, want neither", kind, logged, read.Old, read.New)
		}
	}
}

func TestAColumnsChangesAreNamed(t *testing.T) {
	t.Parallel()
	store := New(nil, Options{})
	changes := store.columnChanges("x", map[string]any{
		"attributes": map[string]any{"name": "B", "account_owner_id": 7}, "old": map[string]any{"name": "A", "title": "gone"},
	})
	written, err := json.Marshal(changes)
	want := `[{"field":"Account Owner Id","old":null,"new":"7"},{"field":"Name","old":"A","new":"B"},{"field":"Title","old":"gone","new":null}]`
	if err != nil || string(written) != want {
		t.Errorf("%s, %v", written, err)
	}
	// An empty list is how an empty object is written; a shape we do not know says nothing.
	for _, odd := range []any{nil, []any{}, "text", []any{1}, map[string]any{"attributes": "no"}} {
		if changes := store.columnChanges("x", odd); len(changes) != 0 {
			t.Errorf("%v: %v", odd, changes)
		}
	}
}

func TestCurrenciesKeepThoseInUse(t *testing.T) {
	t.Parallel()
	known, retired := "EUR", "ITL"
	offered := Currencies([]FieldSetting{{Currency: &known}, {Currency: &retired}, {Currency: &retired}, {}})
	codes := map[string]int{}
	for _, c := range offered {
		codes[c.Code]++
	}
	if len(offered) != 153 || codes["EUR"] != 1 || codes["ITL"] != 1 {
		t.Errorf("%d currencies, EUR %d, ITL %d", len(offered), codes["EUR"], codes["ITL"])
	}
}
