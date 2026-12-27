// Package utf8cut truncates a string to a byte budget without splitting a rune.
//
// Four copies of this had grown in internal/agent, internal/agent/tools (twice) and
// internal/agent/mcptools by 2026-10-26, three of them identical in behaviour. The fourth
// looped utf8.ValidString one byte at a time: on text with an invalid byte before the cut,
// it trimmed back past that byte, which cost O(n²) and threw away valid text after it.
// ValidPrefix is its replacement.
package utf8cut

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Prefix returns the longest prefix of s that fits in max bytes and ends on a rune start.
// A max of zero or less yields "".
func Prefix(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// Ellipsize is Prefix plus "…" when anything was cut, for a value quoted in a message.
func Ellipsize(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return Prefix(s, max) + "…"
}

// RunePrefix returns the first n runes of s, the whole string when it is shorter. It is the cut
// for a bound counted in characters, as Postgres length() counts them.
func RunePrefix(s string, n int) string {
	if n <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}

// EllipsizeRunes is RunePrefix plus "…" when anything was cut, within n runes in all: a string
// longer than n keeps its first n-1 runes. It is for a label bounded in characters.
func EllipsizeRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return RunePrefix(s, n-1) + "…"
}

// OneLine folds s to one line before it is cut to a label: every run of line breaks and spaces is
// one space, and the control and invisible characters (bidi overrides, zero-width and tag
// characters, variation selectors) are dropped, so no text can reorder the words around it or hide
// any of its own.
func OneLine(s string) string {
	visible := strings.Map(func(r rune) rune {
		if !unicode.IsSpace(r) && (unicode.IsControl(r) || unicode.In(r, undrawn...)) && r != emojiStyle {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(visible), " ")
}

// undrawn are the characters that draw nothing of their own: besides the format ones, variation
// selectors and fillers, a run of which can spell hidden bytes to a model.
var undrawn = []*unicode.RangeTable{unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point}

// emojiStyle is the variation selector that gives an emoji its colour.
const emojiStyle = '\ufe0f'

// ValidPrefix is Prefix over s with each invalid UTF-8 sequence replaced by U+FFFD first, so
// the result is always valid UTF-8. It is for text Aura does not control, such as an MCP
// server's descriptions and errors.
func ValidPrefix(s string, max int) string {
	return Prefix(strings.ToValidUTF8(s, "�"), max)
}
