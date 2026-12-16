package tools

import (
	"bytes"
	"encoding/json"
	"strings"
)

// compactJSON returns a JSON object or array with no insignificant whitespace and with the
// HTML-safe escapes \u0026, \u003c and \u003e written as the characters they stand for. Any
// other content is returned unchanged. Key order, number literals and every other escape are
// kept: json.Compact works on tokens and never re-encodes a value.
//
// Measured 2026-12-16 on the lab VM: of 5.19 MB of tool results outside a benchmark, 163 KB was
// indentation and these escapes, mostly from MCP servers that indent them (prd.md §4, 2026-12-16).
func compactJSON(content string) string {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return content
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(trimmed)); err != nil {
		return content
	}
	return unescapeHTMLSafe(buf.Bytes())
}

// unescapeHTMLSafe walks valid compact JSON. A backslash outside a string cannot occur, and
// inside one it always starts a two-byte escape or a \uXXXX escape, so taking escapes whole
// never mistakes an escaped backslash followed by "u0026" for an escape.
func unescapeHTMLSafe(src []byte) string {
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); i++ {
		if src[i] != '\\' || i+1 >= len(src) {
			out.WriteByte(src[i])
			continue
		}
		if src[i+1] == 'u' && i+6 <= len(src) {
			if c, ok := htmlSafeEscape(src[i+2 : i+6]); ok {
				out.WriteByte(c)
				i += 5
				continue
			}
		}
		out.Write(src[i : i+2])
		i++
	}
	return out.String()
}

func htmlSafeEscape(hex []byte) (byte, bool) {
	switch strings.ToLower(string(hex)) {
	case "0026":
		return '&', true
	case "003c":
		return '<', true
	case "003e":
		return '>', true
	}
	return 0, false
}
