package proposals

import (
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 27, 11, 0, 0, 0, time.UTC)

func entry(title string) string {
	return `{"icon":"mail","title":"` + title + `","reason":"Aspetta da ieri.","button":"Prepara","message":"Prepara la risposta."}`
}

func titles(items []Item) string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.Title
	}
	return strings.Join(out, ",")
}

func TestParseKeepsWhatIsWhole(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ answer, want string }{
		"nothing to offer":           {"[]", ""},
		"an empty list, spaced":      {"```json\n[\n]\n```", ""},
		"one":                        {"[" + entry("a") + "]", "a"},
		"four":                       {"[" + entry("a") + "," + entry("b") + "," + entry("c") + "," + entry("d") + "]", "a,b,c"},
		"a fenced block":             {"```json\n[" + entry("a") + "]\n```", "a"},
		"prose around":               {"Ho letto [la posta] e la nota [1]:\n[" + entry("a") + "]\nFatto [x].", "a"},
		"only the first list":        {"[" + entry("a") + "] oppure [" + entry("b") + "]", "a"},
		"inside an object":           {`{"proposals": [` + entry("a") + `]}`, "a"},
		"cut in the second entry":    {"[" + entry("a") + "," + entry("b")[:40], "a"},
		"cut after a comma":          {"[" + entry("a") + ",", "a"},
		"an empty field":             {"[" + entry("") + "," + entry("b") + "]", "b"},
		"only spaces in a field":     {"[" + entry(` \n `) + "," + entry("b") + "]", "b"},
		"a field missing":            {`[{"title":"a","reason":"r","button":"b"},` + entry("b") + "]", "b"},
		"a field of the wrong type":  {`[{"title":7,"reason":"r","button":"b","message":"m"},` + entry("b") + "]", "b"},
		"an entry that is no object": {"[" + entry("a") + `,"b",null,[3],` + entry("c") + "]", "a,c"},
		"the same title twice":       {"[" + entry("a") + "," + entry("A") + "," + entry("b") + "]", "a,b"},
	} {
		items, err := Parse(c.answer, now)
		if err != nil || items == nil || titles(items) != c.want {
			t.Errorf("%s: %q, nil %v, %v, want %q", name, titles(items), items == nil, err, c.want)
		}
	}
}

func TestParseRefusesAnAnswerWithNoUsableList(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]string{
		"nothing":               "",
		"prose":                 "Oggi non c'è [quasi] niente da fare.",
		"cut in its first":      "[" + entry("a [] b")[:60],
		"cut at the start":      "[",
		"no entry is whole":     `[{"title":"a"},{}]`,
		"every one out of time": "[" + withUntil("2026-12-27T10:59:59Z") + "]",
	} {
		if items, err := Parse(answer, now); err == nil {
			t.Errorf("%s: %+v, want an error", name, items)
		}
	}
}

func withUntil(until string) string {
	return strings.TrimSuffix(entry("limited"), "}") + `,"until":"` + until + `"}`
}

func TestParseDropsAnHourThatPassedOrCannotBeRead(t *testing.T) {
	t.Parallel()
	for until, want := range map[string]string{
		"2026-12-27T15:00:00+01:00": "limited,b",
		"2026-12-27T12:00:00+01:00": "b",
		"2026-12-26T15:00:00Z":      "b",
		"2026-12-27T15:00:00":       "b",
		"le 15":                     "b",
		"":                          "limited,b",
	} {
		items, err := Parse("["+withUntil(until)+","+entry("b")+"]", now)
		if err != nil || titles(items) != want {
			t.Errorf("until %q: %q, %v, want %q", until, titles(items), err, want)
		}
	}
	items, err := Parse("["+withUntil("2026-12-27T15:00:00+01:00")+"]", now)
	if err != nil || items[0].Until == nil || !items[0].Until.Equal(time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)) {
		t.Errorf("items = %+v, %v", items, err)
	}
}

func TestParseMakesEachTextOneShortLine(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("è", 300)
	items, err := Parse(`[{"icon":"rocket","title":"Posso\nrispondere <b>ora</b>\u0000","reason":"`+long+`","button":"`+long+`","message":"`+long+`"},`+
		entry(long)+`,{"icon":"document","title":"c","reason":"r","button":"b","message":"m"}]`, now)
	if err != nil || len(items) != 3 {
		t.Fatalf("%d items, %v", len(items), err)
	}
	if got := items[0]; got.Title != "Posso rispondere <b>ora</b>" || got.Icon != "chat" || items[2].Icon != "document" {
		t.Errorf("title %q, icons %q and %q", got.Title, got.Icon, items[2].Icon)
	}
	for name, c := range map[string]struct {
		text  string
		runes int
	}{
		"title": {items[1].Title, 80}, "reason": {items[0].Reason, 200},
		"button": {items[0].Button, 30}, "message": {items[0].Message, 200},
	} {
		if n := len([]rune(c.text)); n != c.runes || !strings.HasSuffix(c.text, "…") {
			t.Errorf("%s is %d characters, want %d and the mark of a cut", name, n, c.runes)
		}
	}
}
