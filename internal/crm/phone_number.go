package crm

import (
	"errors"
	"regexp"
	"strings"
	"unicode"

	"github.com/nyaruka/phonenumbers"
)

var (
	errNotAPhone = errors.New("non è un numero di telefono valido: scrivilo come 02 1234567, o con il prefisso se è estero, come +41 44 668 18 00")
	errTwoPhones = errors.New("non è un numero solo: scrivi un numero per volta, e un interno come +39 02 1234567 int. 12")
)

// home is the country of a number written without its code (W61).
const home = "IT"

var (
	// oneNumber is a number, with or without its country code, and an extension after it. The library alone
	// would find a number inside a sentence, and read letters as the keys of a telephone: "+49 30 123
	// Rosa" as +49 30 123 7672.
	oneNumber = regexp.MustCompile(`(?i)^(?:tel:)?(?:[ (]*(\+[^\pL]+?)|(\(? *\d[^\pL]*?))(?:[ ,;(-]*(?:;ext=|(?:ext|est|interno|int)[.:]?|x) *(\d{1,7}) *\)?)?$`)
	// afterNumber is what may be a second number, or an extension nobody named: "/8", " - 12", "(12)".
	afterNumber = regexp.MustCompile(`(?:/ *\d{1,2}|(?: [\p{Pd}−] *|[\p{Pd}−] +)\d{1,3}|\( *\d{1,3} *\)) *$`)
	digits      = regexp.MustCompile(`\d+`)
)

// storedPhone writes a number as it is kept, valid for its country: +3902123456, an extension after
// it as ;ext=12.
func storedPhone(entry string) (string, error) {
	number, abroad, err := readPhone(entry)
	if err != nil {
		return "", err
	}
	return validPhone(number, abroad)
}

func validPhone(number, abroad *phonenumbers.PhoneNumber) (string, error) {
	switch {
	// +39 (0)331 1234567 is also a number of Gallarate, but who writes the zero in brackets means it goes.
	case isItalianMobile(abroad):
		return writePhone(abroad), nil
	case isValid(number):
		return writePhone(number), nil
	case abroad != nil && isValid(abroad):
		return writePhone(abroad), nil
	}
	return "", errNotAPhone
}

// isValid is the library's answer, except for a voicemail written without + or 00: Google's data has
// Italian ones of 11 and 12 digits from 3, which a number abroad without its code would become.
func isValid(number *phonenumbers.PhoneNumber) bool {
	switch number.GetCountryCodeSource() {
	case phonenumbers.PhoneNumber_FROM_DEFAULT_COUNTRY, phonenumbers.PhoneNumber_FROM_NUMBER_WITHOUT_PLUS_SIGN:
		if phonenumbers.GetNumberType(number) == phonenumbers.VOICEMAIL {
			return false
		}
	}
	return phonenumbers.IsValidNumber(number)
}

// readPhone reads a number as it is written and, when there is one in brackets, without its zero.
func readPhone(entry string) (number, abroad *phonenumbers.PhoneNumber, err error) {
	if len(entry) > phonenumbers.MAX_INPUT_STRING_LENGTH {
		return nil, nil, errNotAPhone
	}
	parts := oneNumber.FindStringSubmatch(strings.TrimSpace(strings.Map(seen, entry)))
	if parts == nil {
		return nil, nil, errNotAPhone
	}
	written, extension := parts[1]+parts[2], "" // one of the two is empty
	if last := afterNumber.FindStringIndex(written); last != nil && isAnother(written, last[0]) {
		return nil, nil, errTwoPhones
	}
	if parts[3] != "" {
		extension = phonenumbers.RFC3966_EXTN_PREFIX + parts[3]
	}
	return parsePhone(written, extension)
}

func parsePhone(written, extension string) (number, abroad *phonenumbers.PhoneNumber, err error) {
	number, err = phonenumbers.ParseAndKeepRawInput(written+extension, home)
	if err != nil {
		return nil, nil, errNotAPhone
	}
	if shorter := strings.Replace(written, "(0)", "", 1); shorter != written {
		// What cannot be read without its zero is read with it alone.
		abroad, _ = phonenumbers.ParseAndKeepRawInput(shorter+extension, home)
	}
	return number, abroad, nil
}

// isAnother tells whether what begins at last is a second number. It is a part of the first in
// "+33 1/42/68/53/00", which is no number without it (W45), and in "+39 02/765/43/21", where the same
// separator stands inside the number too, and not only after the area code as in "+39 02/1234567/8"
// (W51). One digit alone never is: "/8/9" are two extensions.
func isAnother(written string, last int) bool {
	if _, err := storedPhone(written[:last]); errors.Is(err, errNotAPhone) {
		return false
	}
	groups := digits.FindAllStringIndex(written, -1)
	end := len(groups) - 1
	number, abroad, err := parsePhone(written, "")
	if err != nil || groups[end][1]-groups[end][0] == 1 {
		return true
	}
	whole, err := validPhone(number, abroad)
	if err != nil {
		return true
	}
	if number, err = phonenumbers.Parse(whole, phonenumbers.UNKNOWN_REGION); err != nil {
		return true
	}
	subscriber := len(phonenumbers.GetNationalSignificantNumber(number)) - phonenumbers.GetLengthOfNationalDestinationCode(number)
	separator := func(i int) string { return written[groups[i-1][1]:groups[i][0]] }
	for i, after := end, 0; i > 0; i-- {
		if after += groups[i][1] - groups[i][0]; after >= subscriber {
			break // what stands here comes after the area code
		}
		if i < end && separator(i) == separator(end) {
			return false
		}
	}
	return true
}

// seen drops the marks that come with a number copied from another program, which nobody sees, and
// makes every blank one of the keyboard.
func seen(r rune) rune {
	switch {
	case unicode.Is(unicode.Cf, r):
		return -1
	case unicode.IsSpace(r):
		return ' '
	}
	return r
}

func isItalianMobile(number *phonenumbers.PhoneNumber) bool {
	return number.GetCountryCode() == 39 && number.GetNationalNumber() >= 1e9 && phonenumbers.GetNumberType(number) == phonenumbers.MOBILE
}

// writePhone adds the extension, which E.164 has no place for.
func writePhone(number *phonenumbers.PhoneNumber) string {
	written := phonenumbers.Format(number, phonenumbers.E164)
	if extension := number.GetExtension(); extension != "" {
		written += phonenumbers.RFC3966_EXTN_PREFIX + extension
	}
	return written
}
