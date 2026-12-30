//go:build db_integration

package crmserver_test

import (
	"os"
	"path/filepath"
)

// recordedUntouched is when the company of update-with-the-same-values was last saved before the
// scenario, as the recording at hand says: the answer to its first step, which changes nothing.
func recordedUntouched() string {
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "recorded", "scenarios", "update-with-the-same-values.json"))
	if err != nil {
		panic(err)
	}
	var played struct {
		Steps []struct {
			Answer struct {
				StructuredContent struct {
					Data struct {
						Attributes struct {
							Updated string `json:"updated_at"`
						} `json:"attributes"`
					} `json:"data"`
				} `json:"structuredContent"`
			} `json:"answer"`
		} `json:"steps"`
	}
	if err := decode(raw, &played); err != nil || len(played.Steps) == 0 {
		panic("update-with-the-same-values is not a scenario")
	}
	updated := played.Steps[0].Answer.StructuredContent.Data.Attributes.Updated
	if len(updated) < len("2006-01-02T15:04:05") {
		panic("update-with-the-same-values does not say when the company was saved: " + updated)
	}
	return updated[:len("2006-01-02T15:04:05")]
}

// Of the changes. Where one step leaves a record otherwise than the recording has it, the steps after it
// differ by that alone.
func init() {
	const theirName, ourName = " Società Àgorà & Figli ", "Società Àgorà & Figli"
	untouched := recordedUntouched()
	accepted = append(accepted,
		difference{reason: "R13: the words of a refusal are ours", settle: ourRefusal,
			files: []string{"scenarios/update-*", "scenarios/link-*", "scenarios/delete-*"}},
		difference{reason: "spec, anti-goals: an argument nobody declared is refused, not ignored", settle: undeclaredRefused,
			files: []string{"scenarios/update-arguments-nobody-declared#0[12]", "scenarios/delete-with-arguments-nobody-declared#01"}},
		difference{reason: "R23: a choice whose option is gone is not called by its id", settle: goneOptionsNamed,
			files: []string{"scenarios/update-a-deal-through-the-stages#0[46]"}},
		difference{reason: "R23: a choice whose option is gone is not called by its id in the history either", settle: goneStageInHistory,
			files: []string{"scenarios/update-a-deal-through-the-stages#06"}},
		difference{reason: "W8: a name or title is never emptied", settle: refusedInstead("Nome: è obbligatorio."),
			files: []string{"scenarios/update-a-name-to-empty#0[12]"}},
		difference{reason: "W8: a name or title is never emptied", settle: refusedInstead("Titolo: è obbligatorio."),
			files: []string{"scenarios/update-a-name-to-empty#03"}},
		difference{reason: "W6: a day alone is midnight UTC", files: []string{"scenarios/update-a-task-to-done#02"},
			settle: reworded("2027-01-31T23:00", "2027-02-01T00:00", "2027-01-31 23:00", "2027-02-01 00:00")},
		difference{reason: "W14: an empty reference is none", files: []string{"scenarios/update-company-of-a-person#07"},
			settle: savedNothingInstead},
		difference{reason: "W16: a link to a deleted record can be detached", files: []string{"scenarios/link-removed-from-a-deleted-record#01"},
			settle: unlinkedInstead("noteables")},
		difference{reason: "W14: an empty reference is none", files: []string{"scenarios/update-company-owner#04"},
			settle: keptAs("companies", "account_owner_id", "null")},
		difference{reason: "W20: an email in other letters is the same", files: []string{"scenarios/update-emails#05"},
			settle: refusedInstead("Email: Bruna@damico.example è già di Bruna Prova.")},
		difference{reason: "W22: a yes in the history is Italian",
			files:  []string{"scenarios/update-every-field-of-a-company#01", "scenarios/update-every-field-to-null#01"},
			settle: switchesInItalian},
		difference{reason: "W24: links removed at once are written by name", settle: removedLinksInAnyOrder,
			files: []string{"scenarios/update-links-of-a-note#0[12]", "scenarios/update-links-of-a-task#01"}},
		difference{reason: "W8: a name trimmed is the name there is, and nothing changes", settle: nothingSaved,
			files: []string{"scenarios/update-with-the-same-values#02"}},
		difference{reason: "W8: the name was never changed", settle: reworded(theirName, ourName),
			files: []string{"scenarios/update-with-the-same-values#0[2-9]", "scenarios/update-with-the-same-values#1*"}},
		difference{reason: "W8: the record was not touched by the name", files: []string{"scenarios/update-with-the-same-values#0[2-7]"},
			settle: reworded("<now 0000-00-00T00:00:00.000000Z>", untouched+".000000Z", "<step 2 0000-00-00T00:00:00.000000Z>", untouched+".000000Z")},
		difference{reason: "W8: the record was not touched by the name", files: []string{"scenarios/update-with-the-same-values#08"},
			settle: reworded("<step 2 0000-00-00T00:00:00>", untouched)},
		difference{reason: "W15: a tag is the option's own name", settle: reworded("VIP", "vip", "cliente", "Cliente"),
			files: []string{"scenarios/update-with-the-same-values#1*"}},
	)
}
