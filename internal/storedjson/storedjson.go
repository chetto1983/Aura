// Package storedjson checks a JSON value that Aura stores in a Postgres jsonb column and reads
// back later with encoding/json: the reading must be the one the value was judged on.
package storedjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

var (
	// ErrNotJSON is anything that is not exactly one JSON value.
	ErrNotJSON = errors.New("not one JSON value")
	// ErrTooDeep is a value nested deeper than the caller allows.
	ErrTooDeep = errors.New("nested too deep")
)

// RepeatedKeyError names two keys of one object that encoding/json reads as one struct field.
// Earlier equals Later when the key is written twice.
type RepeatedKeyError struct{ Earlier, Later string }

func (e *RepeatedKeyError) Error() string {
	return fmt.Sprintf("the keys %q and %q read as one", e.Earlier, e.Later)
}

// unstorableError names something in valid JSON text that a jsonb column refuses although
// encoding/json accepts it; fix is how to write the value instead.
type unstorableError struct {
	What string
	fix  string
}

func (e *unstorableError) Error() string { return "jsonb cannot store " + e.What }

var (
	errNotUTF8        = &unstorableError{What: "bytes that are not UTF-8", fix: "send the text as UTF-8"}
	errNUL            = &unstorableError{What: `a \u0000 escape`, fix: "leave that escape out"}
	unpairedSurrogate = &unstorableError{What: "a UTF-16 surrogate that is not half of a pair",
		fix: "write the character itself, or both halves of its surrogate pair"}
	errNumericRange = &unstorableError{What: "a number with more than 131072 digits before the decimal point or 16383 after it",
		fix: "write the number with fewer digits, or as a string"}
	errNumericExponent = &unstorableError{What: "a number whose exponent is beyond 1073741823 either way",
		fix: "write the number with a smaller exponent, or as a string"}
)

// MaxDepth is encoding/json's own nesting limit: a value json.Unmarshal reads whole is never
// refused for its depth under it.
const MaxDepth = 10000

// Check reads raw as exactly one JSON value, nested at most maxDepth deep, and refuses it when a
// jsonb round trip would make encoding/json read it differently, or when jsonb refuses it. It
// checks exactly these, and nothing else jsonb might refuse:
//
// Keys: encoding/json matches an object key to a struct field under strings.EqualFold and the
// last match wins (go1.27.4 builds encoding/json on json/v2 by default: v2/fields.go
// matchFoldedName, with the v1 flag MatchCaseSensitiveDelimiter, so dashes and underscores still
// count). jsonb keeps an object's keys sorted by length, then bytes, so after the round trip
// another of two such keys can be the last. Check has no schema, so it refuses such a pair in
// every object, a map's keys included, where Go would keep the two apart.
//
// Numbers: jsonb stores each as a numeric, so one outside numeric's range is refused
// (numericUnstorable). Numbers stay text (UseNumber), so a literal no float64 holds never stops the
// scan, and any scan error is a refusal: nothing is read as clean that was not read whole.
//
// Text: bytes that are not UTF-8, a \u0000 escape, and a \u escape of a UTF-16 surrogate that is
// not half of a pair (checkStorable).
func Check(raw []byte, maxDepth int) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := checkValue(dec, 0, maxDepth); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return ErrNotJSON
	}
	return checkStorable(raw)
}

func checkValue(dec *json.Decoder, depth, maxDepth int) error {
	if depth > maxDepth {
		return ErrTooDeep
	}
	token, err := dec.Token()
	if err != nil {
		return ErrNotJSON
	}
	if number, ok := token.(json.Number); ok {
		return numericUnstorable(string(number))
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	seen := map[string]string{}
	for dec.More() {
		if delim == '{' {
			if err := checkKey(dec, seen); err != nil {
				return err
			}
		}
		if err := checkValue(dec, depth+1, maxDepth); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return ErrNotJSON
	}
	return nil
}

// checkKey reads one key and refuses it when seen holds a key it folds with.
func checkKey(dec *json.Decoder, seen map[string]string) error {
	token, err := dec.Token()
	if err != nil {
		return ErrNotJSON
	}
	key, ok := token.(string)
	if !ok {
		return ErrNotJSON
	}
	folded := foldKey(key)
	if earlier, ok := seen[folded]; ok {
		return &RepeatedKeyError{Earlier: earlier, Later: key}
	}
	seen[folded] = key
	return nil
}

// foldKey maps each rune to the smallest rune of its unicode.SimpleFold orbit, so two keys have
// one foldKey exactly when strings.EqualFold holds between them.
func foldKey(key string) string {
	var b strings.Builder
	for _, r := range key {
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			least = min(least, f)
		}
		b.WriteRune(least)
	}
	return b.String()
}

// checkStorable refuses what jsonb rejects in valid JSON text: bytes that are not UTF-8, a
// \u0000 escape, and a \u escape of a UTF-16 surrogate that is not half of a pair. raw has been
// read whole, so every escape is complete.
func checkStorable(raw []byte) error {
	if !utf8.Valid(raw) {
		return errNotUTF8
	}
	inString := false
	for i := 0; i < len(raw); i++ {
		switch {
		case raw[i] == '"':
			inString = !inString
		case !inString || raw[i] != '\\':
		case raw[i+1] != 'u':
			i++
		default:
			r := escapedRune(raw[i+2 : i+6])
			i += 5
			switch {
			case r == 0:
				return errNUL
			case utf16.IsSurrogate(r):
				if r >= 0xdc00 || i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
					return unpairedSurrogate
				}
				if low := escapedRune(raw[i+3 : i+7]); low < 0xdc00 || low > 0xdfff {
					return unpairedSurrogate
				}
				i += 6
			}
		}
	}
	return nil
}

func escapedRune(hex []byte) rune {
	n, _ := strconv.ParseUint(string(hex), 16, 16)
	return rune(n)
}

// numeric's range, as PostgreSQL 18 parses a jsonb number (src/backend/utils/adt/numeric.c,
// set_var_from_str and make_result_opt_error): an exponent above PG_INT32_MAX/2 in magnitude is
// out of range before anything else; the display scale, the digits written after the point less
// the exponent, can be at most NUMERIC_DSCALE_MAX = 16383; and the leftmost nonzero digit can sit
// at most at 10^131071, the base-10000 weight NUMERIC_WEIGHT_MAX = PG_INT16_MAX. These are the
// "up to 131072 digits before the decimal point; up to 16383 digits after the decimal point" of
// https://www.postgresql.org/docs/18/datatype-numeric.html (Table 8.2). Zero has no leftmost digit,
// so only its exponent and scale count. Every bound was measured on both sides on PostgreSQL 18.6.
const (
	maxNumericExponent = math.MaxInt32 / 2
	maxNumericScale    = 16383
	maxNumericLeftmost = 131071
)

// numericUnstorable is why jsonb refuses number, a literal encoding/json has accepted, or nil when
// it stores it. The exponent is refused on its own, before its digits are counted, as numeric.c
// does.
func numericUnstorable(number string) error {
	mantissa, exponentText, _ := strings.Cut(strings.TrimPrefix(number, "-"), "e")
	if i := strings.IndexByte(mantissa, 'E'); i >= 0 {
		mantissa, exponentText = mantissa[:i], mantissa[i+1:]
	}
	exponent, ok := numericExponent(exponentText)
	if !ok {
		return errNumericExponent
	}
	integer, fraction, _ := strings.Cut(mantissa, ".")
	if len(fraction)-exponent > maxNumericScale {
		return errNumericRange
	}
	significant := strings.TrimLeft(integer+fraction, "0")
	if significant != "" && len(significant)-len(fraction)-1+exponent > maxNumericLeftmost {
		return errNumericRange
	}
	return nil
}

// numericExponent reads an exponent as numeric.c does, refusing it once its magnitude passes
// maxNumericExponent, so no literal can overflow the count.
func numericExponent(text string) (int, bool) {
	sign := 1
	switch {
	case strings.HasPrefix(text, "-"):
		sign, text = -1, text[1:]
	case strings.HasPrefix(text, "+"):
		text = text[1:]
	}
	exponent := 0
	for _, digit := range text {
		exponent = exponent*10 + int(digit-'0')
		if exponent > maxNumericExponent {
			return 0, false
		}
	}
	return sign * exponent, true
}

// Explain words a Check refusal for a model: what the value holds, as a noun phrase, and the one
// change that makes it pass, as an imperative. Both are empty for nil.
func Explain(err error) (problem, fix string) {
	var repeated *RepeatedKeyError
	var unstorable *unstorableError
	switch {
	case err == nil:
		return "", ""
	case errors.As(err, &repeated) && repeated.Earlier == repeated.Later:
		return fmt.Sprintf("the key %q written twice", repeated.Earlier), "write the key once"
	case errors.As(err, &repeated):
		return fmt.Sprintf("the keys %q and %q, which differ only in letter case and count as one key, even inside a map",
			repeated.Earlier, repeated.Later), "keep one of the two keys and drop the other"
	case errors.As(err, &unstorable):
		return unstorable.What + ", which cannot be stored", unstorable.fix
	case errors.Is(err, ErrTooDeep):
		return "values nested deeper than allowed", "nest them less deeply"
	default:
		return "text that is not one complete JSON value", "send one complete JSON value"
	}
}
