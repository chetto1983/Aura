package docfill

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/chetto1983/aura/internal/docfields/names"
)

// maxPieces is how many pieces of a paper's top are offered as its sender.
const maxPieces = 8

// The words around a name are the spike's (spikes/documents-fill/fill.py), and Italian. A word's end
// is written out, RE2's \b knowing ASCII alone.
var (
	joinsPattern  = regexp.MustCompile(`(?i)^` + names.Space + `*(?:e|ed|and|&)` + names.Space)
	hyphenPattern = regexp.MustCompile(names.Space + `+-` + names.Space + `+`)
	// notAName is an e-mail address, a place with its province, a word of address or greeting, an office of
	// a firm, or who a payslip is about.
	notAName = regexp.MustCompile(`(?i)@|\([A-Z]{2}\)$|^(?:spett|egregi|gentil|oggetto|cordiali|distinti|c\. ?a\.` +
		`|(?:ufficio|direzione|amministrazione|reparto|matricola)(?:[^\pL\pN_]|$)|(?:dipendente|lavoratore) ?:)`)
	// employee is the name after "Dipendente:", to the end of its line or to a gap in it.
	employee = regexp.MustCompile(`(?i)(?:^|[^\pL\pN_])(?:dipendente|lavoratore)[\s\pZ]*:[\s\pZ]*[^\n]*?(?:\n|\t| {2}|[,;]| - |$)`)
	// description is an article or a preposition before a small letter: "A tutto il personale".
	description = regexp.MustCompile(`^(?:(?:Il|Lo|La|I|Gli|Le|Un|Una|A|Al|Allo|Alla|Ai|Agli|Alle|Da|Dal|Dalla|Per|Con|In) |L['’])[a-zà-öø-ÿ]`)
	leadPattern = regexp.MustCompile(`(?i)^(?:(?:elaborat|emess|redatt|inviat|fornit|rilasciat|compilat)[oaie] da|a cura di|tra|da:) +`)
	tailPattern = regexp.MustCompile(`(?i) *(?:, *(?:residente|con sede|nat[oa]|domiciliat[oa])(?:[^\pL\pN_].*)?|\([^)]*\))$`)
)

// piecesOf is the first distinct pieces of text that could be a name. A line is cut at the own names,
// at dates and at " - ". What follows an own name on its line describes the owner ("con sede in …")
// and goes, unless it starts with "e" or "and"; so does a label before it ("Azienda:").
func piecesOf(text string, own ownPatterns) []string {
	var out []string
	for line := range strings.FieldsFuncSeq(text, endsALine) {
		parts := []string{line}
		if own.any != nil {
			parts = own.any.Split(line)
		}
		for i, part := range parts {
			label := i < len(parts)-1 && strings.HasSuffix(strings.TrimSpace(part), ":")
			if label || i > 0 && !joinsPattern.MatchString(part) {
				continue
			}
			for _, piece := range hyphenPattern.Split(withoutDates(part), -1) {
				piece = strings.Trim(strings.Join(strings.Fields(piece), " "), " ,;:-")
				if !couldBeAName(piece) || slices.Contains(out, piece) {
					continue
				}
				if out = append(out, piece); len(out) == maxPieces {
					return out
				}
			}
		}
	}
	return out
}

func endsALine(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', '\x1c', '\x1d', '\x1e', '\u0085', '\u2028', '\u2029':
		return true
	}
	return false
}

// withoutDates puts a hyphen in place of every date.
func withoutDates(text string) string {
	var out strings.Builder
	from := 0
	for {
		m := nextDate(text, from)
		if m == nil {
			out.WriteString(text[from:])
			return out.String()
		}
		out.WriteString(text[from:m[0]] + " - ")
		from = m[1]
	}
}

// couldBeAName asks for three letters and a capital, and refuses an address, a number and an amount,
// which have five digits or more.
func couldBeAName(piece string) bool {
	letters, digits, capital := 0, 0, false
	for _, r := range piece {
		switch {
		case unicode.IsLetter(r):
			letters++
			capital = capital || unicode.IsUpper(r)
		case unicode.IsDigit(r):
			digits++
		}
	}
	return letters >= 3 && capital && digits < 5 && !notAName.MatchString(piece) && !description.MatchString(piece)
}

// cleanName is the name in a piece without the words around it: a leading "Elaborato da" or "Ditta:", whatever
// follows its company form and, with no company form, a closing "(venditrice)" or ", residente a …".
// ok is false when what is left is too long for a name.
func cleanName(piece string) (name string, ok bool) {
	name = names.WithoutLabel(leadPattern.ReplaceAllString(names.WithoutLabel(piece), ""))
	if end := names.EndOfForm(name); end >= 0 {
		name = name[:end]
	} else if bare := strings.TrimSpace(tailPattern.ReplaceAllString(name, "")); bare != "" {
		name = bare
	}
	return names.Bounded(name)
}
