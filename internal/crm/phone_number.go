package crm

import (
	"errors"
	"regexp"
	"strings"

	"github.com/nyaruka/phonenumbers"
)

var errNotAPhone = errors.New("non è un numero di telefono valido con il prefisso internazionale, come +39 02 1234567")

// international is a number with its country code and no letters but those that begin an extension.
// The library alone would find a number inside a sentence, and read letters as the keys of a
// telephone: "+49 30 123 Rosa" as +49 30 123 7672.
var international = regexp.MustCompile(`(?i)^\s*(?:tel:)?[\s(]*\+[^\pL]+(?:(?:;ext=|ext\.?|int\.?|x)\s*\d{1,7}\s*)?$`)

// storedPhone writes a number as it is kept, valid for its country: +3902123456, an extension after
// it as ;ext=12.
func storedPhone(entry string) (string, error) {
	number, err := readPhone(entry)
	if err != nil {
		return "", err
	}
	if !phonenumbers.IsValidNumber(number) {
		// An Italian mobile written +39 (0)335 has a zero that no mobile begins with.
		number, err = readPhone(strings.Replace(entry, "(0)", "", 1))
		if err != nil || !phonenumbers.IsValidNumber(number) {
			return "", errNotAPhone
		}
	}
	return writePhone(number), nil
}

func readPhone(entry string) (*phonenumbers.PhoneNumber, error) {
	if !international.MatchString(entry) {
		return nil, errNotAPhone
	}
	number, err := phonenumbers.Parse(entry, phonenumbers.UNKNOWN_REGION)
	if err != nil {
		return nil, errNotAPhone
	}
	return number, nil
}

// writePhone adds the extension, which E.164 has no place for.
func writePhone(number *phonenumbers.PhoneNumber) string {
	written := phonenumbers.Format(number, phonenumbers.E164)
	if extension := number.GetExtension(); extension != "" {
		written += phonenumbers.RFC3966_EXTN_PREFIX + extension
	}
	return written
}
