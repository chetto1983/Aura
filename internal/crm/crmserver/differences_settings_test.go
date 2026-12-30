//go:build db_integration

package crmserver_test

import (
	"cmp"
	"slices"
)

// Of the settings. Their refusals are in the entry of R13 with the others.
func init() {
	accepted = append(accepted,
		difference{reason: "R13, R16: the explanatory texts of a schema are ours", settle: ourSchemaTexts,
			files: []string{"scenarios/settings-field-choice#04"}},
		difference{reason: "R14: no conditions on a related record's fields", settle: noRelatedConditions,
			files: []string{"scenarios/settings-field-choice#04"}},
		difference{reason: "options of one rank go by their ids, where the recording has no order", settle: tagOptionsByID,
			files: []string{"scenarios/settings-field-choice#04"}},
		difference{reason: "W9: the example of a phone is one a filter and a save take", settle: reworded("+1234567890", "+390212345678"),
			files: []string{"scenarios/settings-field-choice#04"}},
		difference{reason: "a currency nobody pays in, which only the route can set, is named by its code", settle: swapped(
			`"rublo sovietico (SUR)"`, `"SUR"`), files: []string{"scenarios/settings-currency#03"}},
		difference{reason: "a name of signs alone makes a field a write can name, not one with no code", settle: swapped(`""`, `"campo"`),
			files: []string{"scenarios/settings-field-codes#07", "scenarios/settings-field-codes#12"}},
		difference{reason: "W22: a yes or no is Sì or No in the history", settle: swapped(`"Yes"`, `"Sì"`),
			files: []string{"scenarios/settings-field-types-beyond-the-form#15"}},
		difference{reason: "options of one rank go by their ids, where the recording has no order", settle: optionsByID,
			files: []string{"scenarios/settings-options-of-a-field-without#03"}},
	)
}

// tagOptionsByID puts the options of a schema's tags in the order of their ids.
func tagOptionsByID(want, got *answer) {
	for _, one := range []*answer{want, got} {
		for _, schema := range answers(one) {
			options, _ := members(schema, "custom_fields")["etichette"]["options"].([]any)
			slices.SortFunc(options, byID)
		}
	}
}

// byID orders two options of an answer by their ids.
func byID(a, b any) int {
	x, _ := a.(map[string]any)["id"].(string)
	y, _ := b.(map[string]any)["id"].(string)
	return cmp.Compare(x, y)
}

// optionsByID puts the options of both answers in the order of their ids.
func optionsByID(want, got *answer) {
	for _, one := range []*answer{want, got} {
		data, _ := routeBody(one)["data"].(map[string]any)
		options, _ := data["options"].([]any)
		slices.SortFunc(options, byID)
	}
}
