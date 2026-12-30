// Package names compares the names of firms and people as papers write them: in capitals or not, with
// accents or without, with their company form or not. The rules are the spike's
// (spikes/documents-fill/FINDINGS.md, "Comparing names").
package names

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// MaxRunes bounds a name read from a paper: a longer line is no name.
const MaxRunes = 120

// Space is any space of a paper's text: RE2's \s knows ASCII alone.
const Space = `[\s\v\x1c-\x1f\x{85}\pZ]`

// CompanyForm is the pattern of S.r.l., S.r.l.s., S.p.A., S.n.c., S.a.s. and S.a.p.a., wherever their
// points and spaces are. The longer S.r.l.s. is tried first. The space or line break after S.r.l. goes with
// it: the decision model's answers were recorded on papers whose own names were taken so. The forms of
// other countries were not measured.
var CompanyForm = strings.ReplaceAll(`s_r_l_s?\.?|s_p_a\.?|s_n_c\.?|s_a_p_a\.?|s_a_s\.?`, "_", Space+`?\.?`+Space+`?`)

var companyForms = NewWhole(CompanyForm)

// Whole finds a pattern, in any case, where no letter or digit touches it. RE2 has no lookaround and
// its \b knows ASCII alone: the character after is matched too, and the one before is read apart.
type Whole struct{ re *regexp.Regexp }

// NewWhole compiles pattern, which must hold no capturing group.
func NewWhole(pattern string) Whole {
	return Whole{regexp.MustCompile(`(?i)(` + pattern + `)(?:[^\pL\pN_]|$)`)}
}

// Next is where the pattern first stands in text at or after from, or -1.
func (w Whole) Next(text string, from int) (start, end int) {
	for {
		m := w.re.FindStringSubmatchIndex(text[from:])
		if m == nil {
			return -1, -1
		}
		start, end = from+m[2], from+m[3]
		if before, _ := utf8.DecodeLastRuneInString(text[:start]); start == 0 || !inWord(before) {
			return start, end
		}
		_, size := utf8.DecodeRuneInString(text[start:])
		from = start + size
	}
}

func inWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

// Split is what stands before, between and after the pattern's places in text.
func (w Whole) Split(text string) []string {
	var out []string
	from := 0
	for {
		start, end := w.Next(text, from)
		if start < 0 {
			return append(out, text[from:])
		}
		out = append(out, text[from:start])
		from = end
	}
}

// WithoutForm is name with a space in place of its company forms.
func WithoutForm(name string) string { return strings.Join(companyForms.Split(name), " ") }

// EndOfForm is where the first company form in name ends, or -1.
func EndOfForm(name string) int {
	_, end := companyForms.Next(name, 0)
	if end < 0 {
		return -1
	}
	return len(strings.TrimRightFunc(name[:end], unicode.IsSpace))
}

// Words is the text's words in small letters and without accents.
func Words(text string) []string {
	plain := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKD.String(text))
	return strings.FieldsFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// Core is the words two spellings of one name share: all but the company form.
func Core(name string) []string { return Words(WithoutForm(name)) }

// Same reports whether two names are one, whatever the case, the accents and the company form.
func Same(a, b string) bool {
	core := Core(a)
	return len(core) > 0 && slices.Equal(core, Core(b))
}

// Index is where the words of name stand one after the other in text, -1 when they do not.
func Index(text, name []string) int {
	if len(name) == 0 {
		return -1
	}
	for i := 0; i+len(name) <= len(text); i++ {
		if slices.Equal(text[i:i+len(name)], name) {
			return i
		}
	}
	return -1
}

// partyLabel is what a paper writes before a party's name to say which one it is: "Ditta:", "Customer :",
// "Spett.le", which needs no colon. Without its colon "Ditta" can be the name's own first word.
var partyLabel = regexp.MustCompile(`(?i)^(?:(?:ditta|cliente|fornitore|mittente|destinatario|company|firm|customer|client|` +
	`supplier|vendor|sender|from|recipient|addressee)` + Space + `*:|(?:spett(?:\.` + Space + `?l[ei]|l[ei]|abil[ei]|\.)|messrs)\.?(?::|` + Space + `))` + Space + `*`)

// WithoutLabel is name without the labels before it: "Spett.le Ditta: Rossi S.r.l." is "Rossi S.r.l.".
// A name that is nothing else stays as it is.
func WithoutLabel(name string) string {
	bare := strings.TrimSpace(name)
	for {
		next := partyLabel.ReplaceAllString(bare, "")
		if next == bare || next == "" {
			return bare
		}
		bare = next
	}
}

// Bounded is a name taken from a paper as it may be shown: one line, without control and invisible
// characters. ok is false for one longer than MaxRunes, or with no letter: a customer's number.
func Bounded(name string) (bounded string, ok bool) {
	visible := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.Is(unicode.C, r) || r == utf8.RuneError:
			return -1
		}
		return r
	}, name)
	bounded = strings.Join(strings.Fields(visible), " ")
	return bounded, strings.ContainsFunc(bounded, unicode.IsLetter) && utf8.RuneCountInString(bounded) <= MaxRunes
}
