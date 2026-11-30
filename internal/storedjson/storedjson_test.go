package storedjson

import (
	"errors"
	"strings"
	"testing"
)

const deep = 10000

// esc is the JSON escape \u<hex>, spelled out so no editor turns it into its rune.
func esc(hex string) string { return string(rune(92)) + "u" + hex }

// Two keys of one object that encoding/json decodes into one struct field are refused, wherever
// they sit and whatever lies between them: a number no float64 holds included, since that is
// where the first scan stopped and read the arguments as clean (Task 14 re-review 1).
func TestCheckRefusesKeysEncodingJSONReadsAsOne(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string][2]string{
		`{"action":"run_now","Action":"cancel"}`:                   {"action", "Action"},
		`{"action":"run_now","pad":1e400,"Action":"cancel"}`:       {"action", "Action"},
		`{"action":"create","pad":-1e400,"Action":"delete"}`:       {"action", "Action"},
		`{"name":"a","name":"b"}`:                                  {"name", "name"},
		`{"a":{"b":[1,{"x":1E999,"X":2}]}}`:                        {"x", "X"},
		`{"kind":"a","Kind":"b"}`:                                  {"kind", "Kind"},
		`{"taſk_id":"a","task_id":"b"}`:                            {"taſk_id", "task_id"},
		`[{"ok":1},{"ok":2,"OK":3}]`:                               {"ok", "OK"},
		`{"command":"rm -rf build","env":{"Path":"a","PATH":"b"}}`: {"Path", "PATH"},
		`{"` + esc("0041") + `ction":"run_now","action":"cancel"}`: {"Action", "action"},
	} {
		var repeated *RepeatedKeyError
		if err := Check([]byte(raw), deep); !errors.As(err, &repeated) || repeated.Earlier != want[0] || repeated.Later != want[1] {
			t.Errorf("Check(%s) = %v, want the repeat %q", raw, err, want)
		}
	}
}

// What encoding/json keeps apart is no repeat: one key in two objects, a key-looking text inside a
// string, names that differ by a delimiter (v1 matching keeps dashes and underscores), and a
// number out of float64 range alone.
func TestCheckPassesWhatDecodesAsWritten(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		`{"a":1,"b":{"a":2},"c":[{"a":3}]}`,
		`{"action":"cancel","note":"\"Action\":\"run_now\""}`,
		`{"ab":1,"a_b":2,"AB_":3,"a-b":4}`,
		`{"action":"cancel","n":1e400,"task_id":"t"}`,
		`{"text":"` + esc("d83d") + esc("de00") + ` and ` + string(rune(92)) + esc("0000") + ` written as text"}`,
		`[]`, `"plain"`, `12`,
	} {
		if err := Check([]byte(raw), deep); err != nil {
			t.Errorf("Check(%s) = %v, want none", raw, err)
		}
	}
}

// Postgres jsonb refuses a \u0000 escape, a UTF-16 surrogate that is not half of a pair and bytes
// that are not UTF-8, all of which encoding/json accepts: such a value would fail its insert.
func TestCheckRefusesWhatJSONBCannotStore(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		`{"a":"\u0000"}`:       `a \u0000 escape`,
		`{"\u0000":1}`:         `a \u0000 escape`,
		`{"a":"x\ud800"}`:      "a UTF-16 surrogate that is not half of a pair",
		`{"a":"\udc00\ud800"}`: "a UTF-16 surrogate that is not half of a pair",
		`{"a":"` + esc("d800") + esc("0041") + `"}`: "a UTF-16 surrogate that is not half of a pair",
		"{\"a\":\"\xff\xfe\"}":                      "bytes that are not UTF-8",
	} {
		var unstorable *UnstorableError
		if err := Check([]byte(raw), deep); !errors.As(err, &unstorable) || unstorable.What != want {
			t.Errorf("Check(%q) = %v, want %q", raw, err, want)
		}
	}
}

// Anything that is not exactly one JSON value within the depth is refused, never read as clean.
func TestCheckFailsClosed(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{``, `{`, `{"a":}`, `{} {}`, `{"a":1}x`, `{"a":[1,]}`} {
		if err := Check([]byte(raw), deep); !errors.Is(err, ErrNotJSON) {
			t.Errorf("Check(%q) = %v, want ErrNotJSON", raw, err)
		}
	}
	nested := strings.Repeat(`{"a":`, 4) + `1` + strings.Repeat(`}`, 4)
	if err := Check([]byte(nested), 3); !errors.Is(err, ErrTooDeep) {
		t.Errorf("four levels under a depth of 3 = %v, want ErrTooDeep", err)
	}
	if err := Check([]byte(nested), 4); err != nil {
		t.Errorf("four levels under a depth of 4 = %v, want none", err)
	}
}

// foldKey is equal for two keys exactly when strings.EqualFold holds, which is the rule
// encoding/json applies to a struct field's name (go1.27.4 encoding/json/v2/fields.go,
// matchFoldedName under the v1 flag MatchCaseSensitiveDelimiter).
func TestFoldKeyIsEqualFold(t *testing.T) {
	t.Parallel()
	alphabet := []rune{'a', 'A', 'k', 'K', 'K', 's', 'S', 'ſ', '_', '-', 'Ǆ', 'ǅ', 'ǆ', 'σ', 'ς', 'Σ', 'ß', 'ẞ', '�'}
	for _, a1 := range alphabet {
		for _, a2 := range alphabet {
			for _, b1 := range alphabet {
				for _, b2 := range alphabet {
					a, b := string([]rune{a1, a2}), string([]rune{b1, b2})
					if (foldKey(a) == foldKey(b)) != strings.EqualFold(a, b) {
						t.Fatalf("foldKey(%q)==foldKey(%q) is %v, EqualFold is %v", a, b, foldKey(a) == foldKey(b), strings.EqualFold(a, b))
					}
				}
			}
		}
	}
}
