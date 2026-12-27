//go:build db_integration

package crmserver_test

import (
	"encoding/json"
	"strings"
)

// The ways a step of a scenario may differ, for the entries of accepted. Each says what ours is to be, so
// that anything else is still a defect.

// refusedInstead is our refusal, with these words in it, of what Relaticle saved.
func refusedInstead(words string) func(want, got *answer) {
	return func(want, got *answer) {
		if !want.IsError && strings.Contains(refusalText(got), words) {
			*want = *got
		}
	}
}

// keptAs is our save of a value, which Relaticle refused or kept otherwise: the one row made in the table
// for it has this JSON in the column, null when it has none.
func keptAs(table, column, value string) func(want, got *answer) {
	return func(want, got *answer) {
		found := 0
		for _, row := range got.Rows {
			row := row.(map[string]any)
			after, _ := row["after"].(map[string]any)
			if held, there := after[column]; row["table"] == table && (there || value == "null") {
				if written, err := json.Marshal(held); err != nil || string(written) != value {
					return
				}
				found++
			}
		}
		if !got.IsError && found == 1 {
			*want = *got
		}
	}
}

// reworded puts ours for theirs in what was recorded, by pairs, in every text and number.
func reworded(pairs ...string) func(want, got *answer) {
	replacer := strings.NewReplacer(pairs...)
	return func(want, _ *answer) {
		want.Value = eachText(want.Value, replacer.Replace)
		for i, row := range want.Rows {
			want.Rows[i] = eachText(row, replacer.Replace)
		}
	}
}

func eachText(value any, rewrite func(string) string) any {
	switch value := value.(type) {
	case map[string]any:
		for name, member := range value {
			value[name] = eachText(member, rewrite)
		}
	case []any:
		for i, entry := range value {
			value[i] = eachText(entry, rewrite)
		}
	case string:
		return rewrite(value)
	case json.Number:
		return json.Number(rewrite(value.String()))
	}
	return value
}

// switchesInItalian is how the history of ours writes a yes.
func switchesInItalian(want, _ *answer) {
	for _, row := range want.Rows {
		after, _ := row.(map[string]any)["after"].(map[string]any)
		properties, _ := after["properties"].(map[string]any)
		changes, _ := properties["custom_field_changes"].([]any)
		for _, change := range changes {
			change := change.(map[string]any)
			if change["type"] != "toggle" && change["type"] != "checkbox" {
				continue
			}
			for _, side := range []string{"old", "new"} {
				if held := change[side].(map[string]any); held["label"] == "Yes" {
					held["label"] = "Sì"
				}
			}
		}
	}
}

// foundNow is the one record of that name, which Relaticle did not find.
func foundNow(name string) func(want, got *answer) {
	return func(want, got *answer) {
		for _, found := range append(answers(want), answers(got)...) {
			if _, listed := found["items"].([]any); !listed {
				return
			}
		}
		for i, found := range answers(got) {
			items := found["items"].([]any)
			theirs := answers(want)[i]["items"].([]any)
			if len(theirs) != 0 || len(items) != 1 || items[0].(map[string]any)["attributes"].(map[string]any)["name"] != name {
				return
			}
		}
		*want = *got
	}
}
