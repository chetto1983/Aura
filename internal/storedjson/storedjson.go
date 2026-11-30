// Package storedjson checks a JSON value that Aura stores in a Postgres jsonb column and reads
// back later with encoding/json: the reading must be the one the value was judged on.
package storedjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// UnstorableError names text a jsonb column refuses although encoding/json accepts it.
type UnstorableError struct{ What string }

func (e *UnstorableError) Error() string { return "jsonb cannot store " + e.What }

// Check reads raw as exactly one JSON value, nested at most maxDepth deep, and refuses it when a
// jsonb round trip would make encoding/json read it differently, or when jsonb refuses it.
//
// Keys: encoding/json matches an object key to a struct field under strings.EqualFold and the
// last match wins (go1.27.4 builds encoding/json on json/v2 by default: v2/fields.go
// matchFoldedName, with the v1 flag MatchCaseSensitiveDelimiter, so dashes and underscores still
// count). jsonb keeps an object's keys sorted by length, then bytes, so after the round trip
// another of two such keys can be the last. Check has no schema, so it refuses such a pair in
// every object, a map's keys included, where Go would keep the two apart.
//
// Numbers stay text (UseNumber), so a literal no float64 holds never stops the scan, and any
// scan error is a refusal: nothing is read as clean that was not read whole.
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
		return &UnstorableError{What: "bytes that are not UTF-8"}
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
				return &UnstorableError{What: `a \u0000 escape`}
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

var unpairedSurrogate = &UnstorableError{What: "a UTF-16 surrogate that is not half of a pair"}

func escapedRune(hex []byte) rune {
	n, _ := strconv.ParseUint(string(hex), 16, 32)
	return rune(n)
}
