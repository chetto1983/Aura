package crm

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// Where storedPhone answers otherwise than the recording: the step, what it keeps and why.
var phoneDifferences = map[string]string{
	// W9: a number that is not valid as written is tried once without the zero in brackets.
	"create-phones-refused/0":  "+393350000000",
	"create-phones-refused/12": "+34911234567",
	// W61: without a country code a number is Italian.
	"create-phones-refused/1": "+39027654321",
	"create-phones-refused/2": "+39027654321",
	"create-phones-refused/3": "+393350000000",
	"upsert-refused/6":        "+393350000000",
}

func TestStoredPhoneIsAsRecorded(t *testing.T) {
	t.Parallel()
	compared, differences := 0, 0
	for _, write := range recordedWrites(t, "phone_number", "json_value") {
		given, _ := write.given.([]any)
		if len(given) != 1 || given[0] == "" {
			continue // the list's rules, not a number's
		}
		written, ok := given[0].(string)
		if !ok {
			continue
		}
		compared++
		kept, err := storedPhone(written)
		if ours, ok := phoneDifferences[write.at]; ok {
			differences++
			if !write.refused || kept != ours || err != nil {
				t.Errorf("%s: %q: %q, %v, want %q where the recording refuses", write.at, written, kept, err, ours)
			}
			continue
		}
		stored, _ := write.stored.([]any)
		switch {
		case write.refused != (err != nil):
			t.Errorf("%s: %q: %q, %v, but refused is %v", write.at, written, kept, err, write.refused)
		case len(stored) > 0 && !slices.Contains(stored, any(kept)):
			t.Errorf("%s: %q: %q, want %v", write.at, written, kept, stored)
		}
	}
	if compared < 30 || differences != len(phoneDifferences) {
		t.Errorf("compared %d numbers, %d of the %d differences", compared, differences, len(phoneDifferences))
	}
}

// W36: what may be two numbers is not guessed, and who wrote it is told how to write an extension.
func TestStoredPhoneIsOneNumber(t *testing.T) {
	t.Parallel()
	for _, written := range []string{
		"+39 02/1234567/8", "+39 02 1234567 - 12", "+39 (0)30/1234567/8", "+49 30/1234567/8", "+39 335/1234567/8", "+39 02 765-43-21 - 8",
		"+39 02 765 43 21/8", "+39 02/765/4321 - 12", "+39 02/1234567/8/9", "+39 02/765/43/21/8", "+39 02 7654321 - 12 - 13", "+39 02 1234567/8", "+33 1/42/68/53/00/12", "+39 (0)335 1234567 - 8", "+39 02 7654321/8", "+39 02 7654321 / 78", "+39 02 765432/3/4", "+39 02 7654321 - 12", "+39 02 7654321 \u2013 1", "+39 02 7654321- 123",
		"02 7654321/8", "02 7654321 - 12", "02 7654321 (12)", "02/1234567/8", "3248682055 / 6", "0039 02 7654321/8",
		"+39 02 7654321 -12", "+39 02 7654321 (12)", "+39 02 7654321(1)", "+39 02 765432\u00a0-\u00a012", "+39 02 7654321 - 12 int. 3",
	} {
		_, err := storedPhone(written)
		_, asked := phone(written)
		if !errors.Is(err, errTwoPhones) || !errors.Is(asked, errTwoPhones) || !strings.Contains(err.Error(), "int. 12") {
			t.Errorf("%q: %v, and in a filter %v", written, err, asked)
		}
	}
}

func TestStoredPhone(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ written, kept string }{
		{"(+39) 02 7654321", "+39027654321"},
		{"+39 02 7654321 int. 12", "+39027654321;ext=12"},
		{"+39 02 7654321 x12", "+39027654321;ext=12"},
		{"+31 (0)20 794 0958", "+31207940958"},
		{"+36 (06)1 234 5678", "+3612345678"},
		{"+378 (0)549 882000", "+3780549882000"},
		{"+1 (0)202 555 0199", "+12025550199"},
		{"+34 (0)91 123 45 67", "+34911234567"},
		{"+39 02\u00a07654321", "+39027654321"},
		// W35: a mobile written with the zero is that mobile, though Gallarate has the same number.
		{"+39 (0)331 1234567", "+393311234567"},
		{"+39 (0)331 1234567 int. 3", "+393311234567;ext=3"},
		{"+39 0331 1234567", "+3903311234567"},
		{"+39 (0)2 7654321", "+39027654321"},
		// W36: an extension is named.
		{"+39 02 7654321 interno 12", "+39027654321;ext=12"},
		{"+39 02 7654321, int 12", "+39027654321;ext=12"},
		{"+39 02 7654321 (int. 12)", "+39027654321;ext=12"},
		{"+39 02 7654321 - est. 12", "+39027654321;ext=12"},
		{"+39 02 7654321 EXT 12", "+39027654321;ext=12"},
		{"+39 02 7654321 int12", "+39027654321;ext=12"},
		{"+39 02 7654321 #12", "+39027654321;ext=12"},
		{"+39 02/1234567", "+39021234567"},
		{"+39 02 765 43 21", "+39027654321"},
		// W45: a last group without which there is no number is a part of it.
		{"+33 1/42/68/53/00", "+33142685300"},
		{"+33 1 - 42 - 68 - 53 - 00", "+33142685300"},
		{"+32 2/555/12/12", "+3225551212"},
		{"+39 335 - 1234 - 567", "+393351234567"},
		{"+39 02 - 7654321", "+39027654321"},
		// W51: so is one that comes after the separator the number itself is written with.
		{"+39 02/765/43/21", "+39027654321"},
		{"+39 02 765/43/21", "+39027654321"},
		{"+39 02 / 765 / 43 / 21", "+39027654321"},
		{"+39 051 - 12 - 34 - 56", "+39051123456"},
		{"+39 0331 - 62 - 34 - 56", "+390331623456"},
		{"+49 30 - 123 - 45 - 67", "+49301234567"},
		{"+49 (0)30/123/45/67", "+49301234567"},
		{"+39 02/765/43/21 int. 8", "+39027654321;ext=8"},
		// W37: marks nobody sees.
		{"\u202a+39 02 7654321\u202c", "+39027654321"},
		{"\u200e+39\u200b 02\u00ad 7654321\ufeff", "+39027654321"},
		{"\u00a0+39 02 7654321\u2007", "+39027654321"},
		// W61: without a country code a number is Italian.
		{"3248682055", "+393248682055"},
		{"324 868 2055", "+393248682055"},
		{"tel:324.868.2055", "+393248682055"},
		{"02 7654321", "+39027654321"},
		{"(02) 7654321", "+39027654321"},
		{"0141 123456", "+390141123456"},
		{"02 7654321 int. 12", "+39027654321;ext=12"},
		{"02 765/43/21", "+39027654321"},
		{"02/765/43/21", "+39027654321"},
		{"02 - 7654321", "+39027654321"},
		{"335 - 1234 - 567", "+393351234567"},
		{"\u202a02 7654321\u202c", "+39027654321"},
		// The 00 of a call abroad is read after a + too.
		{"+0039 02 7654321", "+39027654321"},
		{"0039 02 7654321", "+39027654321"},
		{"0049 30 1234567", "+49301234567"},
		{"39 02 7654321", "+39027654321"},
		{"393248682055", "+393248682055"},
		// The two the refusal gives as examples.
		{"02 1234567", "+39021234567"},
		{"+41 44 668 18 00", "+41446681800"},
		{"391 234 5678", "+393912345678"},
		{"(0)335 0000000", "+393350000000"},
		{"(0)331 1234567", "+393311234567"},
		{"0331 1234567", "+3903311234567"},
		// Eleven or twelve digits that begin with 3 are a voicemail of Italy to Google's data: without
		// their code they are a number abroad, or a mobile with a digit too many.
		{"33 1 42 68 53 00", ""},
		{"34 91 123 45 67", ""},
		{"351 21 234 5678", ""},
		{"385 1 234 5678", ""},
		{"386 1 234 56 78", ""},
		{"335 12345678", ""},
		// Ten digits that are a number of Italy too are read as one, though written for Brussels.
		{"32 2 555 12 12", "+393225551212"},
		{"12", ""},
		{"chiamare dopo", ""},
		{"02 7654321 ufficio", ""},
		{"800 FLOWERS", ""},
		{"02 7654321 / 335 0000000", ""},
		{"+02 7654321", ""},
		// The digits of a VAT number that is a number of Lanzo too, whose code is 0123, are that number.
		{"01234567890", "+3901234567890"},
		// The library would read letters as the keys of a telephone: Rosa is 7672.
		{"+49 30 123 Rosa", ""},
		{"+1 800 FLOWERS", ""},
		{"chiamare +39 02 7654321", ""},
		{"+39 02 7654321 ufficio", ""},
		{"+39 02 7654321 / +39 335 0000000", ""},
		{"+39 (0)(0)335 0000000", ""},
		{"+39 02 7654321\x00", ""},
		{"+", ""},
		{"", ""},
		{strings.Repeat("+39", 1_000_000), ""},
		{"+39" + strings.Repeat(" ", 1_000_000) + "027654321", ""},
	} {
		kept, err := storedPhone(test.written)
		if kept != test.kept || (test.kept == "") != errors.Is(err, errNotAPhone) {
			t.Errorf("%.60q: %q, %v, want %q", test.written, kept, err, test.kept)
		}
		if err != nil {
			continue
		}
		if again, err := storedPhone(kept); again != kept || err != nil {
			t.Errorf("%q stored again: %q, %v", kept, again, err)
		}
		// W26: a number is found however it was written.
		if asked, err := phone(test.written); asked != kept || err != nil {
			t.Errorf("%q is looked for as %q, %v, and stored as %q", test.written, asked, err, kept)
		}
	}
}
