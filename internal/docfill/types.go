package docfill

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/locale"
)

// startingTypes are the ordinary types an empty library starts from, by name alone: a line
// explaining each made the model worse. Only the Italian names were measured.
var startingTypes = []struct{ it, en string }{
	{"Fattura", "Invoice"},
	{"Ricevuta", "Receipt"},
	{"Preventivo", "Quote"}, //nolint:misspell // Italian "preventivo" (quote), not "prevention".
	{"Documento di trasporto", "Delivery note"},
	{"Contratto", "Contract"},
	{"Busta paga", "Payslip"},
	{"Estratto conto", "Bank statement"},
	{"Polizza", "Insurance policy"},
	{"Lettera", "Letter"},
	{"Manuale", "Manual"},
	{"Referto medico", "Medical report"},
	{"Modulo fiscale", "Tax form"},
}

func noneOfTypes(language locale.Lang) decide.Option {
	if none, ok := typeNone[language]; ok {
		return none
	}
	return typeNone[locale.LangEN]
}

// Types is what a paper's type is chosen from: the starting types, in the person's language, then the
// person's own. A starting type the person has, in either language and any case, is theirs and
// stands as they wrote it. One whose name is in left, the names they removed or renamed as
// docfields.NameKey gives them, does not come back. The words of the answer for none cannot be a type.
func Types(own []Name, left []string, language locale.Lang) []Name {
	none := docfields.NameKey(noneOfTypes(language).Name)
	own = slices.DeleteFunc(slices.Clone(own), func(n Name) bool { return docfields.NameKey(n.Name) == none })
	out := make([]Name, 0, len(startingTypes)+len(own))
	for _, starting := range startingTypes {
		is := func(key string) bool {
			return key == docfields.NameKey(starting.it) || key == docfields.NameKey(starting.en)
		}
		if i := slices.IndexFunc(own, func(n Name) bool { return is(docfields.NameKey(n.Name)) }); i >= 0 {
			out = append(out, own[i])
			own = slices.Delete(own, i, i+1)
			continue
		}
		if slices.ContainsFunc(left, is) {
			continue
		}
		name := starting.en
		if language == locale.LangIT {
			name = starting.it
		}
		out = append(out, Name{Name: name})
	}
	return append(out, own...)
}

// typeInText is the type whose name is written first in the text, the longer one when two start
// together.
func typeInText(types []Name, text string) (Name, bool) {
	written := wordsOf(text)
	best, at, length := -1, 0, 0
	for i, t := range types {
		name := wordsOf(t.Name)
		where := indexWords(written, name)
		if where >= 0 && (best < 0 || where < at || where == at && len(name) > length) {
			best, at, length = i, where, len(name)
		}
	}
	if best < 0 {
		return Name{}, false
	}
	return types[best], true
}

// wordsOf is the text's words in small letters and without accents.
func wordsOf(text string) []string {
	plain := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKD.String(text))
	return strings.FieldsFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// indexWords is where the words of name stand one after the other in text, -1 when they do not.
func indexWords(text, name []string) int {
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
