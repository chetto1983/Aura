package crm

import (
	"encoding/json"
	"testing"
)

// An amount is saved as it was asked or not at all: past what a floating-point number tells apart to the
// cent it is refused, not rounded to a neighbour.
func TestAnAmountIsNeverChanged(t *testing.T) {
	t.Parallel()
	for _, sent := range []string{
		`70368744177664.01`, `"70368744177664.01"`, `7.036874417766401e13`, `999999999999999.99`, `1000000000000000.01`, `12.555`, `1e-400000000`,
	} {
		if said := refusal(t, "currency", sent); said == "" {
			t.Errorf("%s is taken", sent)
		}
	}
	for _, sent := range []string{`70368744177664`, `1000000000000000`, `"-1000000000000000"`, `9.87655e4`, `0.1`, `"0.29"`, `-0.0`, `1234567.89`, `" 12.50 "`, `1.500`} {
		if said := refusal(t, "currency", sent); said != "" {
			t.Errorf("%s: %s", sent, said)
		}
	}
}

// A whole number written with a dot or an exponent is read exactly, not through a floating-point number.
func TestAWholeNumberWithADotIsExact(t *testing.T) {
	t.Parallel()
	for written, want := range map[string]int64{
		`9007199254740993.0`: 9007199254740993, `9.007199254740993e15`: 9007199254740993, `-9223372036854775808.0`: -9223372036854775808,
		`42.0`: 42, `4.2e1`: 42,
	} {
		if got, ok := whole(json.Number(written)); !ok || got != want {
			t.Errorf("%s is %d, %t", written, got, ok)
		}
	}
	for _, written := range []string{`9007199254740993.5`, `1.0000000000000000001`, `9223372036854775808.0`, `1e19`, `1e-400000000`} {
		if got, ok := whole(json.Number(written)); ok {
			t.Errorf("%s is taken as %d", written, got)
		}
	}
}
