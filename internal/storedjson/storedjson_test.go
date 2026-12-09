package storedjson

import (
	"errors"
	"strings"
	"testing"
)

const deep = MaxDepth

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
		var unstorable *unstorableError
		if err := Check([]byte(raw), deep); !errors.As(err, &unstorable) || unstorable.What != want {
			t.Errorf("Check(%q) = %v, want %q", raw, err, want)
		}
	}
}

// A jsonb number is a numeric: up to 131072 digits before the decimal point and up to 16383
// after it (PostgreSQL 18 docs, Table 8.2), with an exponent of at most PG_INT32_MAX/2 in
// magnitude (numeric.c set_var_from_str). Each pair below sits on the two sides of one bound,
// every row measured on PostgreSQL 18.6.
func TestCheckRefusesNumbersNumericCannotStore(t *testing.T) {
	t.Parallel()
	zeros := func(n int) string { return strings.Repeat("0", n) }
	stored := []string{
		"1e131071", "9.9e131071", "-1e131071", "1.5e131071", "0.001e131074",
		"1e-16383", "0e-16383", "0.0e-16382", "1." + zeros(16383),
		"0e131072", "0e1073741823", "123e-3", "1E+5", "-0.0", "0", "1e400",
	}
	refused := map[string]*unstorableError{
		"1e131072": errNumericRange, "10e131071": errNumericRange, "-1e131072": errNumericRange,
		"0.001e131075": errNumericRange, "1e-16384": errNumericRange, "1.0e-16383": errNumericRange,
		"0e-16384": errNumericRange, "1." + zeros(16384): errNumericRange, "0." + zeros(16384): errNumericRange,
		"0e-1073741823": errNumericRange,
		"0e1073741824":  errNumericExponent, "1e999999999999": errNumericExponent,
		"1e-999999999999": errNumericExponent, "0e999999999999": errNumericExponent,
	}
	for _, n := range stored {
		if err := Check([]byte(`{"n":[`+n+`]}`), deep); err != nil {
			t.Errorf("Check(%.24s) = %v, want none: jsonb stores it", n, err)
		}
	}
	for n, want := range refused {
		var unstorable *unstorableError
		if err := Check([]byte(`{"n":[`+n+`]}`), deep); !errors.As(err, &unstorable) || unstorable != want {
			t.Errorf("Check(%.24s) = %v, want %q", n, err, want.What)
		}
	}
}

// Explain names what a refused value holds and the one change that makes it pass, and only that:
// a model reads both, so the advice must fit the problem.
func TestExplainSaysWhatToChange(t *testing.T) {
	t.Parallel()
	cases := []struct{ raw, problem, fix string }{
		{`{"a":1,"A":2}`, `the keys "a" and "A", which differ only in letter case and count as one key, even inside a map`,
			"keep one of the two keys and drop the other"},
		{`{"a":1,"a":2}`, `the key "a" written twice`, "write the key once"},
		{`{"a":"x` + esc("0000") + `"}`, "a " + esc("0000") + " escape, which cannot be stored", "leave that escape out"},
		{`{"a":"` + esc("d800") + `"}`, "a UTF-16 surrogate that is not half of a pair, which cannot be stored",
			"write the character itself, or both halves of its surrogate pair"},
		{"{\"a\":\"\xff\"}", "bytes that are not UTF-8, which cannot be stored", "send the text as UTF-8"},
		{`{"n":1e131072}`, "a number with more than 131072 digits before the decimal point or 16383 after it, which cannot be stored",
			"write the number with fewer digits, or as a string"},
		{`{"n":0e1073741824}`, "a number whose exponent is beyond 1073741823 either way, which cannot be stored",
			"write the number with a smaller exponent, or as a string"},
		{`{"a":`, "text that is not one complete JSON value", "send one complete JSON value"},
		{`[[[1]]]`, "values nested deeper than allowed", "nest them less deeply"},
	}
	for _, tc := range cases {
		if problem, fix := Explain(Check([]byte(tc.raw), 1)); problem != tc.problem || fix != tc.fix {
			t.Errorf("Explain(Check(%q)) = %q, %q; want %q, %q", tc.raw, problem, fix, tc.problem, tc.fix)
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

func TestEscapedRuneFullRange(t *testing.T) {
	t.Parallel()
	if got := escapedRune([]byte("0041")); got != 'A' {
		t.Errorf("escapedRune(0041) = %U, want U+0041", got)
	}
	if got := escapedRune([]byte("FFFF")); got != 0xFFFF {
		t.Errorf("escapedRune(FFFF) = %U, want U+FFFF", got)
	}
}
