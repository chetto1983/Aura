package crm

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// Where storedPhone answers otherwise than Relaticle: the step, what it keeps and why.
var phoneDifferences = map[string]string{
	// W9: a number that is not valid as written is tried once without the zero in brackets.
	"create-phones-refused/0":  "+393350000000",
	"create-phones-refused/12": "+34911234567",
}

func TestStoredPhoneIsAsRecorded(t *testing.T) {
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
				t.Errorf("%s: %q: %q, %v, want %q where Relaticle refuses", write.at, written, kept, err, ours)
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

func TestStoredPhone(t *testing.T) {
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
		// W9: a number is found however it was written. Only one too long for its country with the zero
		// in brackets is refused by a filter, because Relaticle was recorded refusing the Spanish one.
		refused := strings.HasPrefix(test.written, "+1 (0)") || strings.HasPrefix(test.written, "+34 (0)")
		if asked, err := phone(test.written); refused != errors.Is(err, errNotAPhone) || !refused && asked != kept {
			t.Errorf("%q is looked for as %q, %v, and stored as %q", test.written, asked, err, kept)
		}
	}
}
