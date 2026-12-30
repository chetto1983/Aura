//go:build db_integration

package crmserver_test

import (
	"encoding/json"
	"slices"
	"strings"
)

// The ways a step of a scenario may differ, for the entries of accepted. Each says what ours is to be, so
// that anything else is still a defect.

// refusedInstead is our refusal, with these words in it, of what the recording saved.
func refusedInstead(words string) func(want, got *answer) {
	return func(want, got *answer) {
		if !want.IsError && strings.Contains(toldBy(got), words) {
			*want = *got
		}
	}
}

// keptAs is our save of a value, which the recording refused: the one row made in the table for it has this
// JSON in the column, null when it has none.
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
		if want.IsError && !got.IsError && found == 1 {
			*want = *got
		}
	}
}

// swapped puts ours where the recorded answer and rows hold theirs, both as JSON. The rest is compared.
func swapped(pairs ...string) func(want, got *answer) {
	ours := map[string]string{}
	for i := 0; i < len(pairs); i += 2 {
		ours[pairs[i]] = pairs[i+1]
	}
	var swap func(any) any
	swap = func(value any) any {
		if written, err := json.Marshal(value); err == nil {
			if instead, found := ours[string(written)]; found {
				var read any
				if decode([]byte(instead), &read) == nil {
					return read
				}
			}
		}
		switch value := value.(type) {
		case map[string]any:
			for name, member := range value {
				value[name] = swap(member)
			}
		case []any:
			for i, entry := range value {
				value[i] = swap(entry)
			}
		}
		return value
	}
	return func(want, _ *answer) {
		want.Value = swap(want.Value)
		for i, row := range want.Rows {
			want.Rows[i] = swap(row)
		}
	}
}

// withoutLine drops the history line of a field the recording gave a value and ours left empty.
func withoutLine(code string) func(want, got *answer) {
	return func(want, _ *answer) {
		want.Rows = slices.DeleteFunc(want.Rows, func(row any) bool {
			after, _ := row.(map[string]any)["after"].(map[string]any)
			properties, _ := after["properties"].(map[string]any)
			changes, _ := properties["custom_field_changes"].([]any)
			return len(changes) == 1 && changes[0].(map[string]any)["code"] == code
		})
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

// goneStageInHistory gives our words to a line of the history that calls by its id the stage that was
// deleted under a deal.
func goneStageInHistory(want, _ *answer) {
	eachChange(want, func(change map[string]any) {
		if old, _ := change["old"].(map[string]any); old != nil && old["label"] == old["value"] && change["code"] == "stage" {
			old["label"] = "Opzione eliminata"
		}
	})
}

// eachChange visits the changes of fields and links in the history lines a step wrote.
func eachChange(a *answer, visit func(change map[string]any)) {
	for _, row := range a.Rows {
		after, _ := row.(map[string]any)["after"].(map[string]any)
		properties, _ := after["properties"].(map[string]any)
		changes, _ := properties["custom_field_changes"].([]any)
		for _, change := range changes {
			visit(change.(map[string]any))
		}
	}
}

// removedLinksInAnyOrder puts each run of lines that take away links of one kind in the order of what they
// say, without the numbers they were given: the recorded order within a run is only that the rows were
// loaded in. Every other row stays where it is.
func removedLinksInAnyOrder(want, got *answer) {
	for _, side := range []*answer{want, got} {
		for start := 0; start < len(side.Rows); {
			kind, end := removedKind(side.Rows[start]), start+1
			for kind != "" && end < len(side.Rows) && removedKind(side.Rows[end]) == kind {
				end++
			}
			if run := side.Rows[start:end]; len(run) > 1 {
				slices.SortStableFunc(run, func(a, b any) int { return strings.Compare(historyContent(a), historyContent(b)) })
				for _, row := range run {
					delete(row.(map[string]any), "id")
				}
			}
			start = end
		}
	}
}

// removedKind is the code of the link a history line takes away, empty for any other row.
func removedKind(row any) string {
	held := row.(map[string]any)
	after, _ := held["after"].(map[string]any)
	properties, _ := after["properties"].(map[string]any)
	changes, _ := properties["custom_field_changes"].([]any)
	if held["table"] != "activity_log" || len(changes) != 1 {
		return ""
	}
	change, _ := changes[0].(map[string]any)
	if now, _ := change["new"].(map[string]any); now == nil || now["value"] != nil || change["type"] != "relation" {
		return ""
	}
	code, _ := change["code"].(string)
	return code
}

// historyContent is what a history row says.
func historyContent(row any) string {
	after, _ := row.(map[string]any)["after"].(map[string]any)
	written, _ := json.Marshal(after["properties"])
	return string(written)
}

// nothingSaved is our answer that changes no row, to a call that changed rows in the recording. The answers
// are still compared.
func nothingSaved(want, got *answer) {
	if !got.IsError && len(got.Rows) == 0 {
		want.Rows = got.Rows
	}
}

// savedNothingInstead is our answer that changes no row, to a call that failed in the recording.
func savedNothingInstead(want, got *answer) {
	if want.IsError && !got.IsError && len(got.Rows) == 0 {
		*want = *got
	}
}

// foundInstead is our save in the one record that has the value, and in no other, where the recording had let a
// second one take it and asked which of the two.
func foundInstead(want, got *answer) {
	asked, _ := routeBody(want)["matches"].([]any)
	found, _ := routeBody(got)["data"].(map[string]any)
	if !want.IsError || got.IsError || len(asked) != 2 || found == nil || found["id"] != asked[0] {
		return
	}
	for _, row := range got.Rows {
		row := row.(map[string]any)
		after, _ := row["after"].(map[string]any)
		if row["id"] != asked[0] && after["entity_id"] != asked[0] && after["subject_id"] != asked[0] {
			return
		}
	}
	*want = *got
}

// unlinkedInstead is our removal of one link, which the recording refused: that row of the table goes, with its
// line in the history, and nothing else changes.
func unlinkedInstead(table string) func(want, got *answer) {
	return func(want, got *answer) {
		if !want.IsError || got.IsError || len(got.Rows) != 2 {
			return
		}
		link, _ := got.Rows[0].(map[string]any)
		line, _ := got.Rows[1].(map[string]any)
		if link["table"] == table && link["change"] == "deleted" && line["table"] == "activity_log" && line["change"] == "created" {
			*want = *got
		}
	}
}

// switchesInItalian is how the history of ours writes a yes.
func switchesInItalian(want, _ *answer) {
	eachChange(want, func(change map[string]any) {
		if change["type"] != "toggle" && change["type"] != "checkbox" {
			return
		}
		for _, side := range []string{"old", "new"} {
			if held := change[side].(map[string]any); held["label"] == "Yes" {
				held["label"] = "Sì"
			}
		}
	})
}

// foundNow is the one record of that name, which the recording did not find.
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
