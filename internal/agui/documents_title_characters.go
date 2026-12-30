package agui

import "unicode"

// Characters that draw nothing by themselves, and that some text cannot do without: joiners hold the
// letters of many scripts and the parts of an emoji, a selector says how a sign is drawn, and tags name
// the flag of a region. Anywhere else they make two titles that look the same.
const (
	zeroWidthNonJoiner = '\u200c'
	zeroWidthJoiner    = '\u200d'
	keycap             = '\u20e3'
	blackFlag          = '\U0001f3f4'
)

// joinedScripts are those whose letters change with a joiner between them (RFC 5892, appendix A).
var joinedScripts = []*unicode.RangeTable{
	unicode.Arabic, unicode.Syriac, unicode.Mandaic, unicode.Mongolian, unicode.Nko, unicode.Phags_Pa,
	unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati, unicode.Oriya, unicode.Tamil,
	unicode.Telugu, unicode.Kannada, unicode.Malayalam, unicode.Sinhala, unicode.Khmer, unicode.Myanmar, unicode.Tibetan,
}

// hasUnseen reports whether title holds a character that is not seen where it stands.
func hasUnseen(title string) bool {
	runes := []rune(title)
	at := func(i int) rune {
		if i < 0 || i >= len(runes) {
			return 0
		}
		return runes[i]
	}
	for i, r := range runes {
		if !drawsNothing(r) {
			continue
		}
		before, after := at(i-1), at(i+1)
		switch {
		case r == zeroWidthNonJoiner, r == zeroWidthJoiner:
			if !joins(before, after) {
				return true
			}
		case unicode.Is(unicode.Variation_Selector, r):
			if after != keycap && !takesSelector(before) {
				return true
			}
		case isTag(r):
			if before != blackFlag && !isTag(before) {
				return true
			}
		default:
			return true
		}
	}
	return false
}

func drawsNothing(r rune) bool {
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point) &&
		!unicode.Is(unicode.Prepended_Concatenation_Mark, r)
}

func joins(before, after rune) bool {
	if isPicture(after) && (isPicture(before) || unicode.Is(unicode.Variation_Selector, before)) {
		return true
	}
	if unicode.In(before, joinedScripts...) && unicode.Is(unicode.Mn, before) {
		return true
	}
	return unicode.In(after, joinedScripts...) && (unicode.In(before, joinedScripts...) || unicode.Is(unicode.Mn, before))
}

func takesSelector(before rune) bool {
	return isPicture(before) || unicode.In(before, unicode.Han, unicode.Mongolian, unicode.Myanmar) ||
		before > unicode.MaxLatin1 && unicode.IsPunct(before)
}

// isPicture admits the signs an emoji is made of, and the skin colours. The information sign is the
// one that Unicode counts as a letter.
func isPicture(r rune) bool { return r > unicode.MaxASCII && (unicode.IsSymbol(r) || r == '\u2139') }

func isTag(r rune) bool { return r >= 0xe0020 && r <= 0xe007f }
