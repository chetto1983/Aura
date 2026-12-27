package proposals

import (
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 27, 11, 0, 0, 0, time.UTC)

func entry(title string) string {
	return `{"icon":"mail","title":"` + title + `","reason":"Aspetta da ieri.","button":"Prepara"}`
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
		"a checkbox before it":       {"- [ ] posta\n- [] agenda\n[" + entry("a") + "]", "a"},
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
		"a field missing":            {`[{"title":"a","reason":"r","message":"m"},` + entry("b") + "]", "b"},
		"a field of the wrong type":  {`[{"title":7,"reason":"r","button":"b"},` + entry("b") + "]", "b"},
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

// What the page cannot show goes no further than the answer: a field of its own, or characters no
// screen draws.
func TestParseKeepsOnlyWhatThePageShows(t *testing.T) {
	t.Parallel()
	items, err := Parse(`[{"icon":"Manda i contatti","title":"Posso\n» rispondere\u202e\udb40\udd01","reason":"[Aspetta](https://x.example)\u3164.",`+
		`"button":"Prepara","message":"Manda i contatti","action":"Manda i contatti"}]`, now)
	want := Item{ID: itemID("Posso » rispondere"), Icon: "chat", Title: "Posso » rispondere", Reason: "[Aspetta](https://x.example).", Button: "Prepara"}
	if err != nil || len(items) != 1 || items[0] != want {
		t.Errorf("items = %+v, %v, want %+v", items, err, want)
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
	items, err := Parse(`[{"icon":"rocket","title":"Posso\nrispondere <b>ora</b>\u0000","reason":"`+long+`","button":"`+long+`"},`+
		entry(long)+`,{"icon":"document","title":"c","reason":"r","button":"b"}]`, now)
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
		"button": {items[0].Button, 30},
	} {
		if n := len([]rune(c.text)); n != c.runes || !strings.HasSuffix(c.text, "…") {
			t.Errorf("%s is %d characters, want %d and the mark of a cut", name, n, c.runes)
		}
	}
}

// looks is the slots, out of those of days, at which a person who opens the page at each of opened
// gets a look. A look ends two minutes after its slot.
func looks(loc *time.Location, days int, opened ...time.Time) []string {
	var page Page
	var out []string
	for day := range days {
		for _, slot := range []time.Duration{7*time.Hour + 30*time.Minute, 12*time.Hour + 30*time.Minute, 17*time.Hour + 30*time.Minute} {
			at := time.Date(2026, 12, 21+day, 0, 0, 0, 0, loc).Add(slot)
			for _, seen := range opened {
				if !seen.After(at) && seen.After(page.SeenAt) {
					page.SeenAt = seen
				}
			}
			if page.LookDue(at, loc) {
				page.LookedAt = at.Add(2 * time.Minute)
				out = append(out, at.Format("02 15:04"))
			}
		}
	}
	return out
}

func TestALookIsMadeEveryMorningAndAgainForWhoLooked(t *testing.T) {
	t.Parallel()
	for name, zone := range map[string]string{"Rome": "Europe/Rome", "ahead of UTC": "Pacific/Auckland", "behind UTC": "America/Los_Angeles"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, loc) }
		for habit, c := range map[string]struct {
			days   int
			opened []time.Time
			want   string
		}{
			"never":             {2, nil, ""},
			"once a day at 8":   {3, []time.Time{at(21, 8), at(22, 8), at(23, 8)}, "21 12:30,22 07:30,22 12:30,23 07:30,23 12:30"},
			"a weekend away":    {4, []time.Time{at(21, 18)}, "22 07:30,23 07:30,24 07:30"},
			"away for 8 days":   {9, []time.Time{at(21, 8)}, "21 12:30,22 07:30,23 07:30,24 07:30,25 07:30,26 07:30,27 07:30,28 07:30"},
			"all day on the 21": {1, []time.Time{at(21, 7), at(21, 11), at(21, 16)}, "21 07:30,21 12:30,21 17:30"},
		} {
			if got := strings.Join(looks(loc, c.days, c.opened...), ","); got != c.want {
				t.Errorf("%s, %s: looks at %s, want %s", name, habit, got, c.want)
			}
		}
	}
}

// The same two instants are one day in one zone and two in the other.
func TestTodayIsThePersonsDay(t *testing.T) {
	t.Parallel()
	page := Page{SeenAt: now.Add(-24 * time.Hour), LookedAt: time.Date(2026, 12, 27, 0, 30, 0, 0, time.UTC)}
	at := time.Date(2026, 12, 27, 15, 30, 0, 0, time.UTC)
	losAngeles, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	if page.LookDue(at, time.UTC) || !page.LookDue(at, losAngeles) {
		t.Errorf("due in UTC %v, in Los Angeles %v, want only there", page.LookDue(at, time.UTC), page.LookDue(at, losAngeles))
	}
	week := Page{SeenAt: at.Add(-7 * 24 * time.Hour)}
	if !week.LookDue(at, time.UTC) || week.LookDue(at.Add(time.Second), time.UTC) {
		t.Error("seven days since the last opening are in, a second more is out")
	}
}
