//go:build db_integration || crm_oracle

package crmtest

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	ulid = regexp.MustCompile(`\b0[0-9a-hjkmnp-tv-z]{25}\b`)
	uuid = regexp.MustCompile(`\b[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}\b`)
	// moment is a time in any of the forms Relaticle and Postgres write it.
	moment = regexp.MustCompile(`\b(\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d)(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)?`)
	digit  = regexp.MustCompile(`\d`)
	// ciphered is an encrypted value of Laravel's: `{"iv":` and the rest, in base64.
	ciphered = regexp.MustCompile(`eyJpdiI6[A-Za-z0-9+/=]+`)
	// upload is what create-upload-url calls a file still to come: Relaticle's three parts, or ours, the
	// uuid it will have with the end of its name.
	upload = regexp.MustCompile(`\b(?:0[0-9A-Z]{25}\.0[0-9A-Z]{25}|[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})\.[\w.-]+`)
	// object is an id in capitals with the end of a name after it: a file in the bucket. Alone it is the
	// example that a schema gives.
	object    = regexp.MustCompile(`\b0[0-9A-HJKMNP-TV-Z]{25}\.[a-z]+\b`)
	expires   = regexp.MustCompile(`\bexpires=(\d{10})\b`)
	signature = regexp.MustCompile(`\bsignature=[0-9a-f]{64}\b`)
	mark      = regexp.MustCompile(`<(id|uuid|upload|object) \d+>`)
)

// idForms are the forms of the ids, in the order in which they are looked for.
var idForms = []struct {
	kind string
	form *regexp.Regexp
}{{"upload", upload}, {"object", object}, {"id", ulid}, {"uuid", uuid}}

// eachID rewrites the ids of a text, and leaves the end of a file's name as it is.
func eachID(text string, rewrite func(kind, id string) string) string {
	for _, one := range idForms {
		text = one.form.ReplaceAllStringFunc(text, func(found string) string {
			id, end := found, ""
			if one.kind == "object" {
				id, end, _ = strings.Cut(found, ".")
				end = "." + end
			}
			return rewrite(one.kind, id) + end
		})
	}
	return text
}

// Names puts marks in the place of what is new at every run of a scenario, the ids it makes and the
// time it runs at, so that two runs can be compared:
//
//   - `<id 1>` and `<uuid 1>` are the ids made, numbered as they appear in the scenario, and
//     `<noteables 1>` those of a table that counts its rows;
//   - `<now 0000-00-00T00:00:00Z>` is the time of the step, in the form it was written in, and
//     `<step 1 …>` that of an earlier step;
//   - `<upload 1>` is a file still to come, and `<object 1>` the name of one in the bucket;
//   - `<now+1800 …>` is half an hour after the step, until when a link is good, `<now+300 …>` five minutes
//     after it, and `<signature>` what signs the link;
//   - `<encrypted>` is a value kept encrypted.
//
// An id that the recorded rows or the scenario's own calls hold stays as it is.
type Names struct {
	known  map[string]bool
	marks  map[string]string // the id, or a table and its number, → the mark
	ids    map[string]string // the mark → the id
	counts map[string]int
	steps  [][2]time.Time
}

// NewNames starts a scenario on the recorded rows, whose ids are known.
func NewNames(rows string) *Names {
	n := &Names{known: map[string]bool{}, marks: map[string]string{}, ids: map[string]string{}, counts: map[string]int{}}
	n.Know(rows)
	return n
}

// Know takes the ids in a text as given: those of the recorded rows, and those a call names.
func (n *Names) Know(text string) {
	for _, form := range []*regexp.Regexp{ulid, uuid} {
		for _, id := range form.FindAllString(text, -1) {
			n.known[id] = n.marks[id] == ""
		}
	}
}

// Step begins the next step, which runs between two moments. A step must not start in the second in which
// another has written.
func (n *Names) Step(from, to time.Time) {
	n.steps = append(n.steps, [2]time.Time{from.UTC().Truncate(time.Second), to.UTC()})
}

// Mark returns the value with the marks in it. They are numbered in the order of the names of an object
// and of the entries of a list.
func (n *Names) Mark(value any) any {
	return walk(value, func(text string) string {
		return eachID(n.markFixed(text), func(kind, id string) string { return n.markID(kind, id, id) })
	})
}

// Unmark puts the ids of this run where a recorded call has their marks.
func (n *Names) Unmark(t testing.TB, value any) any {
	t.Helper()
	return walk(value, func(text string) string {
		return mark.ReplaceAllStringFunc(text, func(name string) string {
			if n.ids[name] == "" {
				t.Fatalf("no step has made %s yet", name)
			}
			return n.ids[name]
		})
	})
}

// markFixed puts the marks that take no number.
func (n *Names) markFixed(text string) string {
	text = signature.ReplaceAllString(expires.ReplaceAllStringFunc(text, n.markExpiry), "signature=<signature>")
	return ciphered.ReplaceAllString(moment.ReplaceAllStringFunc(text, n.markMoment), "<encrypted>")
}

// markExpiry marks the second until which a link is good.
func (n *Names) markExpiry(text string) string {
	seconds, err := strconv.ParseInt(strings.TrimPrefix(text, "expires="), 10, 64)
	if err != nil {
		return text
	}
	if when, found := n.when(time.Unix(seconds, 0)); found {
		return "expires=<" + when + ">"
	}
	return text
}

// lives are how long after a step a moment of its own can be: a link to upload and a link to read end then.
var lives = []time.Duration{0, 5 * time.Minute, 30 * time.Minute}

// when says of which step a moment is.
func (n *Names) when(at time.Time) (string, bool) {
	for i, step := range slices.Backward(n.steps) {
		for _, life := range lives {
			if began := at.Add(-life); began.Before(step[0]) || began.After(step[1]) {
				continue
			}
			when := "now"
			if i < len(n.steps)-1 {
				when = fmt.Sprintf("step %d", i+1)
			}
			if life > 0 {
				when += fmt.Sprintf("+%.0f", life.Seconds())
			}
			return when, true
		}
	}
	return "", false
}

func (n *Names) markID(kind, id, key string) string {
	if n.known[key] {
		return id
	}
	if n.marks[key] == "" {
		n.counts[kind]++
		n.marks[key] = fmt.Sprintf("<%s %d>", kind, n.counts[kind])
		n.ids[n.marks[key]] = id
	}
	return n.marks[key]
}

func (n *Names) markMoment(text string) string {
	at, read := readMoment(text)
	if !read {
		return text
	}
	when, found := n.when(at)
	if !found {
		return text
	}
	// The date and the time are of this run. The fraction and the offset are how it is written.
	written := len(moment.FindStringSubmatch(text)[1])
	return "<" + when + " " + digit.ReplaceAllString(text[:written], "0") + text[written:] + ">"
}

// readMoment reads a time without an offset as UTC.
func readMoment(text string) (time.Time, bool) {
	text = strings.Replace(text, " ", "T", 1)
	for _, form := range []string{time.RFC3339Nano, "2006-01-02T15:04:05"} {
		if at, err := time.Parse(form, text); err == nil {
			return at, true
		}
	}
	return time.Time{}, false
}

// sortKey is a change's content with every id that has no mark yet written the same.
func (n *Names) sortKey(t testing.TB, change Change) []byte {
	t.Helper()
	blind := func(_, id string) string {
		switch {
		case n.known[id]:
			return id
		case n.marks[id] != "":
			return n.marks[id]
		}
		return "<new>"
	}
	key := []any{change.Change, change.Before, change.After, change.ID}
	return canonical(t, walk(key, func(text string) string {
		return eachID(n.markFixed(text), blind)
	}))
}

// markChange marks a changed row. The number of a row that was there before the scenario stays.
func (n *Names) markChange(change Change) Change {
	if number, isNumber := change.ID.(int64); !isNumber {
		change.ID = n.Mark(change.ID)
	} else if key := fmt.Sprintf("%s %d", change.Table, number); change.Change == Created || n.marks[key] != "" {
		change.ID = n.markID(change.Table, fmt.Sprint(number), key)
	}
	change.Before = n.markColumns(change.Before)
	change.After = n.markColumns(change.After)
	return change
}

func (n *Names) markColumns(columns map[string]any) map[string]any {
	if columns == nil {
		return nil
	}
	return n.Mark(columns).(map[string]any)
}

// walk rewrites every text in a value, the names of its objects included, in one fixed order.
func walk(value any, rewrite func(string) string) any {
	switch value := value.(type) {
	case string:
		return rewrite(value)
	case []any:
		entries := make([]any, 0, len(value))
		for _, entry := range value {
			entries = append(entries, walk(entry, rewrite))
		}
		return entries
	case map[string]any:
		object := make(map[string]any, len(value))
		for _, name := range slices.Sorted(maps.Keys(value)) {
			object[rewrite(name)] = walk(value[name], rewrite)
		}
		return object
	}
	return value
}
