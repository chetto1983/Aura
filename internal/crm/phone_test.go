package crm

import (
	"errors"
	"testing"
)

func TestPhoneIsWrittenAsItIsKept(t *testing.T) {
	for _, test := range []struct {
		written, kept string
		refused       error
	}{
		// What Relaticle kept of each when it was asked to store it.
		{"+44 (0)20 7946 0958", "+442079460958", nil},
		{"+44 020 7946 0959", "+442079460959", nil},
		{"+49 (0)30 123456", "+4930123456", nil},
		{"+33 (0)1 23 45 67 89", "+33123456789", nil},
		{"+41 (0)44 668 18 00", "+41446681800", nil},
		{"+31 (0)20 794 0958", "+31207940958", nil},
		{"+43 (0)1 234567", "+431234567", nil},
		{"+46 (0)8 123 456 78", "+46812345678", nil},
		{"+358 (0)9 123 4567", "+35891234567", nil},
		{"+90 (0)212 123 45 67", "+902121234567", nil},
		{"+39 (0)2 123456", "+3902123456", nil},
		{"+39 02 123456", "+3902123456", nil},
		{"+378 (0)549 882000", "+3780549882000", nil},
		{"+1 202-555-0101 ext. 12", "+12025550101;ext=12", nil},
		// It refused these two.
		{"+34 (0)91 123 45 67", "", errUnknownZero},
		{"+1 (0)202 555 0199", "", errUnknownZero},
		// Never seen, or not a zero alone: it is told to the person, not guessed.
		{"+32 (0)2 123 45 67", "", errUnknownZero},
		{"+353 (0)1 234 5678", "", errUnknownZero},
		{"+36 (06)1 234 5678", "", errUnknownZero},
		{"+44\u00a020\u00a07946\u00a00958 ", "+442079460958", nil},
		{"+34 91 123 45 67", "+34911234567", nil},
		{"02 123456", "", errNotAPhone},
		{"+39 02 1", "", errNotAPhone},
		{"+39 1234567890123456", "", errNotAPhone},
		{"", "", errNotAPhone},
	} {
		if kept, err := phone(test.written); kept != test.kept || !errors.Is(err, test.refused) {
			t.Errorf("%q: %q, %v, want %q, %v", test.written, kept, err, test.kept, test.refused)
		}
	}
}
