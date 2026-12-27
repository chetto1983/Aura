package docfill

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func isoOf(dates []writtenDate) []string {
	var out []string
	for _, d := range dates {
		out = append(out, d.iso)
	}
	return out
}

func TestDatesAreReadAsTheyAreWritten(t *testing.T) {
	for text, want := range map[string][]string{
		"il 22/04/2026, il 2-4-26 e il 3.12.2025":       {"2026-04-22", "2026-04-02", "2025-12-03"},
		"2026-04-22 e 2026/5/1":                         {"2026-04-22", "2026-05-01"},
		"8 aprile 2026":                                 {"2026-04-08"},
		"8\u00a0APRILE\u00a02026":                       {"2026-04-08"},
		"29/02/2024":                                    {"2024-02-29"},
		"31/02/2026, 29/02/2026, 00/01/2026, 1/13/2026": nil,
		"31.12.1989 e 01.01.2041":                       nil,
		"01.01.1990 e 31.12.2040":                       {"1990-01-01", "2040-12-31"},
		"112/04/2026, 12/04/20261, 12026-04-22":         nil,
		"tel. 049 1234567, IBAN IT60X0542811101":        nil,
		"8 april 2026":                                  nil,
	} {
		assert.Equal(t, want, isoOf(datesIn(text, len(text))), text)
	}
}

// The text is cut at 4,000 characters: a date the cut goes through is not the shorter date it leaves.
func TestADateTheCutGoesThroughIsNotRead(t *testing.T) {
	text := "Data: 14/04/2026"

	assert.Empty(t, datesIn(text, len("Data: 14/04/20")))
	assert.Equal(t, []string{"2026-04-14"}, isoOf(datesIn(text, len(text))))
}

func TestADateIsShownOnItsOwnLine(t *testing.T) {
	long := strings.Repeat("è", 70)
	for text, want := range map[string]string{
		"sopra\nD.D.T. n. 31 del 22/04/2026\nsotto":        "D.D.T. n. 31 del [22/04/2026]",
		long + " 22/04/2026 " + long:                       strings.Repeat("è", 59) + " [22/04/2026] " + strings.Repeat("è", 19),
		"Assunto il 01/03/2021    Periodo di retribuzione": "Assunto il [01/03/2021]    Periodo di retri",
	} {
		assert.Equal(t, want, datesIn(text, len(text))[0].line)
	}
	thrice := "a 1/2/2026\nb 01/02/2026\nc 1-2-2026"
	twice := dateOptions(datesIn(thrice, len(thrice)))
	assert.Len(t, twice, 1)
	assert.Equal(t, "a [1/2/2026] … b [01/02/2026]", twice[0].Description)
}

func TestTheDateAfterItsCueWordOrPlace(t *testing.T) {
	for text, want := range map[string]string{
		"Scadenza 30/06/2026 Data: 14/04/2026":     "2026-04-14",
		"DATA EMISSIONE 14/04/2026":                "2026-04-14",
		"Data documento : 14/04/2026":              "2026-04-14",
		"Emessa il 14/04/2026":                     "2026-04-14",
		"emesso il: 14/04/2026":                    "2026-04-14",
		"Borgosile, 8 aprile 2026":                 "2026-04-08",
		"  Forlì, lì 8 aprile 2026  \nGentile":     "2026-04-08",
		"San Donà, 8 aprile 2026":                  "2026-04-08",
		"Data scadenza: 30/06/2026":                "",
		"Borgosile, 8 aprile 2026 alle ore dieci":  "",
		"in riferimento alla sua, 8 aprile 2026":   "",
		"Validata 14/04/2026":                      "",
		"Data ordine n. 5 del 14/04/2026":          "",
		"nessuna data":                             "",
		"Data: 31/02/2026\nEmessa il 2 marzo 2026": "2026-03-02",
	} {
		got, found := cuedDate(datesIn(text, len(text)))
		assert.Equal(t, want, got.iso, text)
		assert.Equal(t, want != "", found, text)
	}
}
