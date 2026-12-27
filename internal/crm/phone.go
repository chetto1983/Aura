package crm

import (
	"regexp"

	"github.com/nyaruka/phonenumbers"
)

var notDigits = regexp.MustCompile(`\D`)

// phone writes a number a filter asks for as it is kept. One that no country has is looked for all
// the same and found nowhere, as Relaticle does. What has not the length of a number of its country is
// refused as written, even where storedPhone would drop a zero in brackets: recorded of +34 (0)91.
func phone(written string) (string, error) {
	number, err := readPhone(written)
	if err != nil || !phonenumbers.IsPossibleNumber(number) {
		return "", errNotAPhone
	}
	if stored, err := storedPhone(written); err == nil {
		return stored, nil
	}
	return writePhone(number), nil
}
