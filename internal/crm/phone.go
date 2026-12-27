package crm

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Numbers are kept as +3902123456, an extension after them as ;ext=12.

// international is a phone number with its country code and, after it, an extension.
var international = regexp.MustCompile(`(?i)^\+([\d\s().\-/]+?)(?:\s*(?:;ext=|ext\.?|int\.?|x)\s*(\d{1,7}))?$`)

var (
	notDigits = regexp.MustCompile(`\D`)
	// homeZero is what follows the country code only for who calls from inside the country, in brackets.
	homeZero = regexp.MustCompile(`\(0\d*\)`)
)

// Some countries dial a zero before their numbers at home that is no part of them abroad, and some
// numbers keep it. These are the countries Relaticle was seen to do it for: of any other it is not
// known.
var (
	dropsZero = strings.Fields("31 33 41 43 44 46 49 90 358")
	keepsZero = []string{"39", "378"}
)

var (
	errNotAPhone   = errors.New("non è un numero di telefono con il prefisso internazionale, come +39 02 123456")
	errUnknownZero = errors.New("ha uno zero tra parentesi che per quel Paese non so leggere: scrivi il numero come si chiama dall'estero, senza parentesi")
)

// phone writes a number as it is kept.
func phone(written string) (string, error) {
	written = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, written))
	parts := international.FindStringSubmatch(written)
	if parts == nil {
		return "", errNotAPhone
	}
	number := notDigits.ReplaceAllString(parts[1], "")
	begins := func(country string) bool { return strings.HasPrefix(number, country) }
	if i := slices.IndexFunc(dropsZero, begins); i >= 0 {
		country := dropsZero[i]
		number = country + strings.TrimPrefix(number[len(country):], "0")
	} else if homeZero.MatchString(parts[1]) && !slices.ContainsFunc(keepsZero, begins) {
		return "", errUnknownZero
	}
	if len(number) < 6 || len(number) > 15 {
		return "", errNotAPhone
	}
	if parts[2] != "" {
		return "+" + number + ";ext=" + parts[2], nil
	}
	return "+" + number, nil
}
