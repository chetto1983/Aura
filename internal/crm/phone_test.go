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
		{"+39 (0)2 123456", "+3902123456", nil},
		{"+39 02 123456", "+3902123456", nil},
		{"+1 202-555-0101 ext. 12", "+12025550101;ext=12", nil},
		// It refused this one.
		{"+34 (0)91 123 45 67", "", errUnknownZero},
		// R22: of a country the recording does not show, the zero in brackets is refused and any other kept.
		{"+31 (0)20 794 0958", "", errUnknownZero},
		{"+31 020 794 0958", "+310207940958", nil},
		{"+378 (0)549 882000", "", errUnknownZero},
		{"+1 (0)202 555 0199", "", errUnknownZero},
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
