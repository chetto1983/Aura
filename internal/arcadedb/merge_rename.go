package arcadedb

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// renameInStatement rewrites a merged entity's name inside a fact's statement, the way a person
// would: only where the name stands as a word, never where the statement already says the
// survivor's name (folding "Giulia" onto "Giulia Rossi" must not write "Giulia Rossi Rossi"), and
// without doubling a full stop when the survivor's name ends with one ("ACME S.p.A.").
func renameInStatement(statement, source, target string) string {
	if source == "" {
		return statement
	}
	held := nameSpans(statement, target)
	var out strings.Builder
	rest := 0
	for from := 0; ; {
		at := strings.Index(statement[from:], source)
		if at < 0 {
			break
		}
		start, end := from+at, from+at+len(source)
		from = end
		if !standsAsWord(statement, start, end) || insideSpan(held, start, end) {
			continue
		}
		out.WriteString(statement[rest:start])
		out.WriteString(target)
		rest = end
		if strings.HasSuffix(target, ".") && strings.HasPrefix(statement[end:], ".") {
			rest++
			from = rest
		}
	}
	out.WriteString(statement[rest:])
	return out.String()
}

type nameSpan struct{ start, end int }

// nameSpans lists where name occurs in text, as byte ranges.
func nameSpans(text, name string) []nameSpan {
	var spans []nameSpan
	if name == "" {
		return spans
	}
	for from := 0; ; {
		at := strings.Index(text[from:], name)
		if at < 0 {
			return spans
		}
		spans = append(spans, nameSpan{from + at, from + at + len(name)})
		from += at + len(name)
	}
}

func insideSpan(spans []nameSpan, start, end int) bool {
	for _, span := range spans {
		if span.start <= start && end <= span.end {
			return true
		}
	}
	return false
}

// standsAsWord is false when the match continues a word on either side: "Acme" in "Acmeville".
// An edge of the name that is not a letter or digit ("S.p.A.") cannot continue a word.
func standsAsWord(text string, start, end int) bool {
	first, _ := utf8.DecodeRuneInString(text[start:end])
	last, _ := utf8.DecodeLastRuneInString(text[start:end])
	before, _ := utf8.DecodeLastRuneInString(text[:start])
	after, _ := utf8.DecodeRuneInString(text[end:])
	if start > 0 && isWordRune(first) && isWordRune(before) {
		return false
	}
	return end >= len(text) || !isWordRune(last) || !isWordRune(after)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
