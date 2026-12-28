package crm

import (
	"errors"
	"regexp"

	"github.com/nyaruka/phonenumbers"
)

var notDigits = regexp.MustCompile(`\D`)

// phone writes a number a filter asks for as storedPhone keeps it. One that no country has is looked
// for all the same and found nowhere, as Relaticle does, unless it has not even the length of one.
func phone(written string) (string, error) {
	stored, err := storedPhone(written)
	if err == nil || errors.Is(err, errTwoPhones) {
		return stored, err
	}
	number, _, err := readPhone(written)
	if err != nil || !phonenumbers.IsPossibleNumber(number) {
		return "", errNotAPhone
	}
	return writePhone(number), nil
}
