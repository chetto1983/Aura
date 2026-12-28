package docfill

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/chetto1983/aura/internal/docfields/names"
)

// Own are the names a person's papers are made out to: their own and their firms'. They are kept
// apart because a firm can be a paper's correspondent and the person never is.
type Own struct {
	Person string
	Firms  []string
}

// OwnNames reads them from the profile's name and company, where a comma separates the firms.
func OwnNames(name, company string) Own {
	var own Own
	if len(names.Core(name)) > 0 {
		own.Person = oneLine(name)
	}
	for firm := range strings.SplitSeq(company, ",") {
		known := slices.ContainsFunc(own.Firms, func(f string) bool { return names.Same(f, firm) })
		if len(names.Core(firm)) > 0 && !known {
			own.Firms = append(own.Firms, oneLine(firm))
		}
	}
	return own
}

func oneLine(name string) string { return composed(strings.Join(strings.Fields(name), " ")) }

// composed writes an accented letter as one character: a PDF may keep the accent apart.
func composed(text string) string { return norm.NFC.String(text) }

// maxTurned bounds the names looked for with any of their words first: the pattern grows with the
// square of the words. A longer one is looked for as written and with its last word first.
const maxTurned = 6

// spellings is the person's name with each of its words first: "Maria De Luca" is "De Luca Maria" too.
func (o Own) spellings() []string {
	parts := strings.Fields(o.Person)
	out := []string{o.Person}
	for first := 1; first < len(parts); first++ {
		if len(parts) <= maxTurned || first == len(parts)-1 {
			out = append(out, strings.Join(slices.Concat(parts[first:], parts[:first]), " "))
		}
	}
	return out
}

// Is reports whether name is one of them, the person's with its words in any order.
func (o Own) Is(name string) bool { return o.isPerson(name) || o.isFirm(name) }

func (o Own) isPerson(name string) bool {
	person := slices.Sorted(slices.Values(names.Core(o.Person)))
	return len(person) > 0 && slices.Equal(person, slices.Sorted(slices.Values(names.Core(name))))
}

// isFirm reports whether name is one of the person's firms.
func (o Own) isFirm(name string) bool {
	return slices.ContainsFunc(o.Firms, func(firm string) bool { return names.Same(firm, name) })
}

// ownPatterns find the own names in a text: each firm, the person, and any of them.
type ownPatterns struct {
	firms       []names.Whole
	person, any *names.Whole
}

func (o Own) patterns() ownPatterns {
	var p ownPatterns
	var all []string
	for _, firm := range o.Firms {
		pattern := ownPattern(firm)
		p.firms, all = append(p.firms, names.NewWhole(pattern)), append(all, pattern)
	}
	// One word alone is too common to look for.
	if spellings := o.spellings(); len(spellings) > 1 {
		for i, spelling := range spellings {
			spellings[i] = ownPattern(spelling)
		}
		person := strings.Join(spellings, "|")
		p.person, all = new(names.NewWhole(person)), append(all, person)
	}
	if len(all) > 0 {
		p.any = new(names.NewWhole(strings.Join(all, "|")))
	}
	return p
}

var (
	wordPattern = regexp.MustCompile(`[\pL\pN_]+`)
	// ownForm is the company form after an own name, wherever its points and spaces are.
	ownForm = strings.ReplaceAll(`(?:s_?\.?_?r_?\.?_?l_?\.?_?s?|s_?\.?_?p_?\.?_?a|s_?\.?_?n_?\.?_?c|s_?\.?_?a_?\.?_?s|`+
		`s_?\.?_?a_?\.?_?p_?\.?_?a)\.?`, "_", names.Space)
)

// ownPattern is an own name with any spaces and punctuation between its words, with or without its
// company form.
func ownPattern(name string) string {
	words := wordPattern.FindAllString(names.WithoutForm(name), -1)
	for i, word := range words {
		words[i] = withOrWithoutAccents(word)
	}
	return strings.Join(words, `[^\pL\pN]+`) + `(?:(?:,|` + names.Space + `)+` + ownForm + `)?`
}

// withOrWithoutAccents lets "Società" be the "SOCIETA'" of a letterhead in capitals.
func withOrWithoutAccents(word string) string {
	var out strings.Builder
	for _, r := range word {
		if plain := []rune(norm.NFD.String(string(r))); len(plain) > 1 {
			out.WriteString("[" + string(r) + string(plain[0]) + "]")
			continue
		}
		out.WriteString(regexp.QuoteMeta(string(r)))
	}
	return out.String()
}

// firmsIn is the own firms text writes, in the order they are first written.
func (o Own) firmsIn(text string, p ownPatterns) []string {
	type written struct {
		at   int
		firm string
	}
	var found []written
	for i, pattern := range p.firms {
		if at, _ := pattern.Next(text, 0); at >= 0 {
			found = append(found, written{at, o.Firms[i]})
		}
	}
	slices.SortFunc(found, func(a, b written) int { return cmp.Or(a.at-b.at, strings.Compare(a.firm, b.firm)) })
	firms := make([]string, 0, len(found))
	for _, f := range found {
		firms = append(firms, f.firm)
	}
	return firms
}
