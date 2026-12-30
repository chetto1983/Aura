//go:build db_integration

package crmserver_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
)

// difference is one way the service answers otherwise than recorded, on purpose.
type difference struct {
	// reason is why, with the section of the spec or the ruling that decided it.
	reason string
	// files are the answers it is about, folder/name without the extension, as path.Match patterns.
	// A folder is always named: each pattern must explain something in its folder, or the replay of
	// that folder fails, so that the list never excuses more than is still different.
	files []string
	// settle makes want and got agree on what may differ, and leaves the rest for the comparison.
	settle func(want, got *answer)
}

// accepted is the one list of differences from the recording. Whatever is not here is a defect.
var accepted = []difference{
	{reason: "ids are made at each installation", files: []string{"new/*"}, settle: idsAside},
	{reason: "R13: the words of a refusal are ours", files: []string{"records/*", "filters/*", "overview/*", "scenarios/create-*", "scenarios/settings-*"}, settle: ourRefusal},
	{reason: "R13, R16: the explanatory texts of a schema are ours", files: []string{"records/schema-*", "new/schema-*"}, settle: ourSchemaTexts},
	{reason: "R14: no conditions on a related record's fields", files: []string{"records/schema-*", "new/schema-*"}, settle: noRelatedConditions},
	{reason: "R14: a condition on a related record's fields is refused", files: []string{"filters/left-out-*"}, settle: relatedConditionRefused},
	{reason: "spec, anti-goals: an argument nobody declared is refused, not ignored", settle: undeclaredRefused,
		files: []string{"account/argument-nobody-declared", "filters/search-argument-nobody-declared",
			"records/get-argument-nobody-declared", "records/schema-argument-nobody-declared", "overview/*-argument-nobody-declared",
			"scenarios/create-with-fields-that-are-not-there#0[56]", "scenarios/create-task-assignees#10"}},
	{reason: "R10: a choice sorts in the order of its options", files: []string{"records/sort-choice-that-was-moved"}, settle: anyOrder},
	{reason: "R11: a search finds what HTML stores escaped", files: []string{"filters/search-apostrophe", "filters/search-apostrophe-of-a-text"}, settle: foundEscaped},
	{reason: "W26: a filter reads a number as a write does, its zero in brackets included", files: []string{"filters/phone-34-with-zero"}, settle: answeredInstead},
	{reason: "W61: a number without its country code is Italian", files: []string{"filters/phone-has-any-without-prefix"}, settle: answeredInstead},
	{reason: "R23: deals of stages that are gone are one row, with no id in its name", settle: stagesThatAreGone,
		files: []string{"overview/pipeline-*", "overview/summary-*"}},
	{reason: "R23: a choice whose option is gone is not called by its id", settle: goneOptionsNamed,
		files: []string{"records/*", "filters/*"}},
	{reason: "R7: sums are exact to the cent", files: []string{"overview/pipeline-*"}, settle: toTheCent},
	{reason: "R8: pipeline rows of one count have an order of ours", files: []string{"overview/pipeline-*"}, settle: rowsInOurOrder},
	{reason: "R9: the pipeline's days are the person's", settle: ourAnswer,
		files: []string{"overview/pipeline-of-a-day-in-rome", "overview/pipeline-of-the-next-day-in-rome"}},
	{reason: "spec 8: the history goes further back than 30 days", files: []string{"overview/history-of-thirty-one-days"}, settle: answeredInstead},

	{reason: "W6: a day alone is midnight UTC", files: []string{"scenarios/create-task-due-in-three-time-zones#*"}, settle: reworded(
		"2027-01-14T23:00", "2027-01-15T00:00", "2027-01-14 23:00", "2027-01-15 00:00", "2027-07-14T22:00", "2027-07-15T00:00", "2027-07-14 22:00", "2027-07-15 00:00",
		"2027-01-14T10:00", "2027-01-15T00:00", "2027-01-14 10:00", "2027-01-15 00:00", "2027-07-14T10:00", "2027-07-15T00:00", "2027-07-14 10:00", "2027-07-15 00:00")},
	{reason: "W7: a day is written YYYY-MM-DD", settle: refusedInstead("come 2026-12-31"),
		files: []string{"scenarios/create-date#10", "scenarios/create-date#1[123]", "scenarios/create-date-time#08"}},
	{reason: "W8: a name has no blanks at its edges", files: []string{"scenarios/create-name-kept#03"}, settle: reworded("  Blanks Srl  ", "Blanks Srl")},
	{reason: "W8: a name has no blanks at its edges", files: []string{"scenarios/create-title-kept#02"}, settle: reworded("  Con blanks  ", "Con blanks")},
	{reason: "W8: a name has no blanks at its edges", files: []string{"scenarios/create-name-with-blanks-then-found#0[14]"}, settle: reworded("  Bordo Srl ", "Bordo Srl")},
	{reason: "W8: a name has no blanks at its edges", files: []string{"scenarios/create-name-with-blanks-then-found#0[23]"}, settle: foundNow("Bordo Srl")},
	{reason: "W8: a name of blanks alone, hard ones too, is none", files: []string{"scenarios/create-name-kept#09"}, settle: refusedInstead("Nome: è obbligatorio.")},
	{reason: "W9: the example of a phone is one a filter and a save take", files: []string{"records/schema-*", "new/schema-*"},
		settle: reworded("+1234567890", "+390212345678")},
	{reason: "W83: the example of a choice is one of the field's own labels", files: []string{"records/schema-*", "new/schema-*", "scenarios/settings-field-choice#04"},
		settle: ownChoiceAsExample},
	{reason: "W9: an Italian mobile with a zero in brackets", files: []string{"scenarios/create-phones-refused#01"},
		settle: keptAs("custom_field_values", "json_value", `["+393350000000"]`)},
	{reason: "W9: a zero in brackets that is no part of the number", files: []string{"scenarios/create-phones-refused#13"},
		settle: keptAs("custom_field_values", "json_value", `["+34911234567"]`)},
	{reason: "W61: a number without its country code is Italian", files: []string{"scenarios/create-phones-refused#02"},
		settle: keptAs("custom_field_values", "json_value", `["+39027654321"]`)},
	{reason: "W61: a number without its country code is Italian", files: []string{"scenarios/create-phones-refused#03"},
		settle: keptAs("custom_field_values", "json_value", `["+39027654321"]`)},
	{reason: "W61: a number without its country code is Italian", files: []string{"scenarios/create-phones-refused#04"},
		settle: keptAs("custom_field_values", "json_value", `["+393350000000"]`)},
	{reason: "W70: a phone field holds up to five numbers", files: []string{"scenarios/create-phones-refused#14"},
		settle: keptAs("custom_field_values", "json_value", `["+39027654321","+39027654322"]`)},
	{reason: "W70: a link field holds up to five addresses", files: []string{"scenarios/create-links-refused#14"},
		settle: keptAs("custom_field_values", "json_value", `["https://uno.example","https://due.example"]`)},
	{reason: "a link that opens another window has noopener; W10: its attributes are in alphabetical order", files: []string{"scenarios/create-note-from-html#14"},
		settle: reworded(`target="_blank" rel="x"`, `rel="x noopener" target="_blank"`)},
	{reason: "W38: what a browser puts on a line of its own is a paragraph", files: []string{"scenarios/create-note-from-other-html#03"},
		settle: reworded(`hmf<img src="https://a.example/b.png">c`, `<p>h</p><p>m</p><p>f</p><p><img src="https://a.example/b.png"></p><p>c</p>`)},
	{reason: "W38: a form and an option are lines, and the title of a page goes", files: []string{"scenarios/create-note-from-other-html#04"},
		settle: reworded("botnti", "<p>b</p><p>o</p><p>t</p>nt")},
	{reason: "W38: a term and what is said of it are lines", files: []string{"scenarios/create-note-from-other-html#09"},
		settle: reworded("<li>x</li></ol>td", "<li>x</li></ol><p>t</p><p>d</p>")},
	{reason: "W28: a div is a paragraph", files: []string{"scenarios/create-note-from-other-html#05"},
		settle: reworded("<p>attributi</p>d", "<p>attributi</p><p>d</p>")},
	{reason: "W10: no style is kept", files: []string{"scenarios/create-note-from-other-html#06"},
		settle: reworded(`title="t" width="10" style="width: 10px; height: 20px;" height="20"`, `width="10" height="20" title="t"`)},
	{reason: "W10: an address is written as the sanitiser read it", files: []string{"scenarios/create-note-from-other-html#07"},
		settle: reworded("HTTP://", "http://", `" https://a.example "`, `"https://a.example"`)},
	{reason: "W10: a caption loose inside a table comes before it", files: []string{"scenarios/create-note-from-other-html#08"},
		settle: reworded("<table><tbody>c<tr>", "<p>c</p><table><tbody><tr>", "c<table><tbody>", "<p>c</p><table><tbody>")},
	{reason: "W14: an empty reference is none", files: []string{"scenarios/create-company-owner#04"}, settle: keptAs("companies", "account_owner_id", "null")},
	{reason: "W14: an empty reference is none", files: []string{"scenarios/create-person-company#03"}, settle: keptAs("people", "company_id", "null")},
	{reason: "W15: a tag is the option's own name", files: []string{"scenarios/create-tags#02"}, settle: reworded("VIP", "vip")},
	{reason: "W15: a tag is trimmed", files: []string{"scenarios/create-tags#07"}, settle: reworded(" ai bordi ", "ai bordi")},
	{reason: "W15: a tag in other letters is the same", files: []string{"scenarios/create-tags#06"}, settle: swapped(
		`["doppia lettera","Doppia Lettera"]`, `["doppia lettera"]`, `"doppia lettera, Doppia Lettera"`, `"doppia lettera"`,
		`[{"id":"doppia lettera","label":"doppia lettera"},{"id":"Doppia Lettera","label":"Doppia Lettera"}]`,
		`[{"id":"doppia lettera","label":"doppia lettera"}]`)},
	{reason: "W15: a tag of blanks alone leaves no line in the history", files: []string{"scenarios/create-tags#13"}, settle: withoutLine("etichette")},
	{reason: "W15: a tag of blanks alone is dropped", files: []string{"scenarios/create-tags#13"},
		settle: swapped(`["  "]`, `[]`, `[{"id":"  ","label":"  "}]`, `[]`)},
	{reason: "W15: a tag is a text", files: []string{"scenarios/create-tags#1[45]"}, settle: refusedInstead("Etichette: deve essere un elenco di soli testi.")},
	{reason: "W18: an encrypted field is not written", files: []string{"scenarios/create-encrypted#0[123]"}, settle: refusedInstead("è cifrato")},
	{reason: "W19: a whole number is exact", files: []string{"scenarios/create-number#06"}, settle: reworded("9007199254740992", "9007199254740993", "9.007199254741E+15", "9007199254740993")},
	{reason: "W19: a whole number is exact, to the largest", files: []string{"scenarios/create-number-refused#07"},
		settle: keptAs("custom_field_values", "integer_value", "9223372036854775807")},
	{reason: "W20: an email in other letters is the same", files: []string{"scenarios/create-emails-of-somebody-else#02"},
		settle: refusedInstead("Email: ada.esempio@agora.example è già di Ada Esempio.")},
	{reason: "W32: an address twice in one list, in other letters, is kept once", files: []string{"scenarios/create-emails-twice-in-one-list#02"},
		settle: swapped(
			`["tripla@esempio.example","Tripla@Esempio.example"]`, `["tripla@esempio.example"]`,
			`"tripla@esempio.example, Tripla@Esempio.example"`, `"tripla@esempio.example"`,
			`[{"id":"tripla@esempio.example","label":"tripla@esempio.example"},{"id":"Tripla@Esempio.example","label":"Tripla@Esempio.example"}]`,
			`[{"id":"tripla@esempio.example","label":"tripla@esempio.example"}]`)},
	{reason: "W22: a yes in the history is Italian", files: []string{"scenarios/create-toggle#*", "scenarios/create-checkbox#*", "scenarios/create-company-every-field#*"},
		settle: switchesInItalian},
	{reason: "review of the recording: an amount is written in full", files: []string{"scenarios/create-currency#05"}, settle: reworded("1.0E+15", "1000000000000000")},
	{reason: "W25: a number or a yes in a rich text is its text", files: []string{"scenarios/create-note-from-text#14"},
		settle: swapped(`"12"`, `"<p>12</p>"`)},
	{reason: "W25: a number or a yes in a rich text is its text", files: []string{"scenarios/create-note-from-text#15"},
		settle: swapped(`"1"`, `"<p>1</p>"`)},
}

// What a tool says when the fault is not the caller's, of a read and of a save.
const (
	failureText     = "Il CRM non è riuscito a rispondere, riprova tra poco."
	saveFailureText = "Il CRM non è riuscito a salvare. Prima di riprovare controlla se il salvataggio c'è già."
)

// refusalText is what a refusal says, empty when the answer is none or the fault is not the caller's.
func refusalText(a *answer) string {
	object, _ := a.Value.(map[string]any)
	blocks, _ := object["content"].([]any)
	if !a.IsError || len(blocks) != 1 {
		return ""
	}
	said, _ := blocks[0].(map[string]any)
	text, _ := said["text"].(string)
	if text == failureText || text == saveFailureText {
		return ""
	}
	return text
}

// ourRefusal leaves to compare that both refuse, as long as ours says something. Of a route, the
// status is compared too.
func ourRefusal(want, got *answer) {
	if want.IsError && refusalText(got) != "" {
		want.Value = got.Value
		return
	}
	wanted, ours := routeBody(want), routeBody(got)
	if said, _ := ours["message"].(string); want.IsError && got.IsError && wanted != nil && said != "" && said != failureText {
		wanted["message"] = said
		delete(wanted, "errors") // the same by field, which Aura does not read
	}
}

// toldBy is what a refusal says, of a tool or of a route.
func toldBy(a *answer) string {
	if said, _ := routeBody(a)["message"].(string); a.IsError && said != failureText && said != saveFailureText {
		return cmp.Or(refusalText(a), said)
	}
	return refusalText(a)
}

func routeBody(a *answer) map[string]any {
	object, _ := a.Value.(map[string]any)
	body, _ := object["body"].(map[string]any)
	return body
}

func rows(found map[string]any) []map[string]any {
	listed, _ := found["rows"].([]any)
	var rows []map[string]any
	for _, row := range listed {
		if row, ok := row.(map[string]any); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

// stagesThatAreGone gives our name to the recorded row of a stage that is gone. The recording holds
// one such stage; TestDealsOfADeletedStageAreCounted has more.
func stagesThatAreGone(want, _ *answer) {
	const theirs, ours = "Unknown stage (", "Fase eliminata"
	for _, found := range answers(want) {
		for _, row := range rows(found) {
			if label, _ := row["label"].(string); strings.HasPrefix(label, theirs) {
				row["label"] = ours
			}
		}
		deals, _ := found["opportunities"].(map[string]any)
		byStage, _ := deals["by_stage"].(map[string]any)
		for label, amounts := range byStage {
			if strings.HasPrefix(label, theirs) {
				delete(byStage, label)
				byStage[ours] = amounts
			}
		}
	}
}

// goneOptionsNamed gives our words to a recorded stage that is called by its id, its option being
// gone: the one choice of the recording that was deleted under a record.
func goneOptionsNamed(want, _ *answer) {
	var named func(any)
	named = func(value any) {
		switch value := value.(type) {
		case map[string]any:
			custom, _ := value["custom_fields"].(map[string]any)
			stage, _ := custom["stage"].(map[string]any)
			if id, ok := stage["id"].(string); ok && stage["label"] == id {
				stage["label"] = "Opzione eliminata"
			}
			for _, member := range value {
				named(member)
			}
		case []any:
			for _, entry := range value {
				named(entry)
			}
		}
	}
	named(want.Value)
}

// toTheCent rounds the recorded sums of floating-point numbers, 4273.299999999999, to the cent.
func toTheCent(want, _ *answer) {
	for _, found := range answers(want) {
		for _, summed := range append(rows(found), found) {
			if sum, ok := summed["total_amount"].(json.Number); ok {
				if exact, ok := new(big.Rat).SetString(sum.String()); ok {
					summed["total_amount"] = json.Number(exact.FloatString(2))
				}
			}
		}
	}
}

// rowsInOurOrder puts the recorded rows as ours are to come: by falling count, then by label. Ours are
// left as answered.
func rowsInOurOrder(want, _ *answer) {
	for _, found := range answers(want) {
		listed, _ := found["rows"].([]any)
		slices.SortFunc(listed, func(a, b any) int {
			one, _ := a.(map[string]any)
			other, _ := b.(map[string]any)
			count, _ := one["count"].(json.Number).Int64()
			theirs, _ := other["count"].(json.Number).Int64()
			return cmp.Or(cmp.Compare(theirs, count), strings.Compare(fmt.Sprint(one["label"]), fmt.Sprint(other["label"])))
		})
	}
}

// ourAnswer takes ours for theirs where both answer; TestPipelineDaysAreThePersons says what ours is.
func ourAnswer(want, got *answer) {
	if !want.IsError && !got.IsError {
		*want = *got
	}
}

// answers are the objects a tool's answer holds: the structured one and the one in the text.
func answers(a *answer) []map[string]any {
	object, _ := a.Value.(map[string]any)
	var found []map[string]any
	if structured, ok := object["structuredContent"].(map[string]any); ok {
		found = append(found, structured)
	}
	blocks, _ := object["content"].([]any)
	for _, block := range blocks {
		block, _ := block.(map[string]any)
		if text, ok := block["text"].(map[string]any); ok {
			found = append(found, text)
		}
	}
	return found
}

// members are the objects among the values of the object at key.
func members[V any](of map[string]V, key string) map[string]map[string]any {
	found := map[string]map[string]any{}
	object, _ := any(of[key]).(map[string]any)
	for name, value := range object {
		if member, ok := value.(map[string]any); ok {
			found[name] = member
		}
	}
	return found
}

// sameText blanks a text both sides have, so that one missing, or empty in ours, is still a
// difference.
func sameText(want, got map[string]any, key string) {
	_, inWant := want[key].(string)
	ours, _ := got[key].(string)
	if inWant && ours != "" {
		want[key], got[key] = "", ""
	}
}

// ourSchemaTexts are the sentences of a schema. A description under options is a person's, and is
// compared, as are the names of operators, types and fields.
func ourSchemaTexts(want, got *answer) {
	gotten := answers(got)
	for i, wanted := range answers(want) {
		if i >= len(gotten) {
			return
		}
		for _, key := range []string{"description", "usage", "tools_hint"} {
			sameText(wanted, gotten[i], key)
		}
		for _, group := range []string{"fields", "writable_relationships"} {
			sameTexts(members(wanted, group), members(gotten[i], group), "description")
		}
		sameTexts(members(wanted, "custom_fields"), members(gotten[i], "custom_fields"), "input_format")
		counts, _ := wanted["aggregate_includes"].(map[string]any)
		ourCounts, _ := gotten[i]["aggregate_includes"].(map[string]any)
		for name := range counts {
			sameText(counts, ourCounts, name)
		}

		filters, ourFilters := members(wanted, "filterable_fields"), members(gotten[i], "filterable_fields")
		for name, field := range filters {
			// A relation's is R14's.
			if field["type"] != "relation" {
				sameText(field, ourFilters[name], "operand")
			}
		}
		types, ourTypes := members(filters, "types"), members(ourFilters, "types")
		sameTexts(types, ourTypes, "matching", "partial_matching")
		for name, kind := range types {
			sameTexts(members(kind, "sub_fields"), members(ourTypes[name], "sub_fields"), "matches")
		}
	}
}

// sameTexts is sameText for some keys of each member.
func sameTexts(want, got map[string]map[string]any, keys ...string) {
	for name, member := range want {
		for _, key := range keys {
			sameText(member, got[name], key)
		}
	}
}

// ownChoiceAsExample takes our example of a choice for the recording's fixed one, when it is a label of the
// field, alone or in a list as theirs is.
func ownChoiceAsExample(want, got *answer) {
	theirs := map[string]bool{`"In progress"`: true, `["Enterprise","EU"]`: true}
	gotten := answers(got)
	for i, wanted := range answers(want) {
		if i >= len(gotten) {
			return
		}
		ours := members(gotten[i], "custom_fields")
		for code, field := range members(wanted, "custom_fields") {
			written, _ := json.Marshal(field["example"])
			example, isList := ours[code]["example"].([]any)
			if !isList {
				example = []any{ours[code]["example"]}
			}
			options, _ := field["options"].([]any)
			own := len(example) == 1 && slices.ContainsFunc(options, func(option any) bool {
				return option.(map[string]any)["label"] == example[0]
			})
			if _, wasList := field["example"].([]any); theirs[string(written)] && own && wasList == isList {
				field["example"] = ours[code]["example"]
			}
		}
	}
}

// noRelatedConditions takes from a relation of filterable_fields the examples of conditions on the
// related record, and the operand that describes them.
func noRelatedConditions(want, got *answer) {
	gotten := answers(got)
	for i, wanted := range answers(want) {
		if i >= len(gotten) {
			return
		}
		ours := members(gotten[i], "filterable_fields")
		for name, field := range members(wanted, "filterable_fields") {
			if field["type"] != "relation" {
				continue
			}
			delete(field, "nested_example")
			delete(field, "nested_custom_field_example")
			sameText(field, ours[name], "operand")
		}
	}
}

// relatedConditionRefused is our refusal of a filter the recording takes, when it is that one.
func relatedConditionRefused(want, got *answer) {
	if !want.IsError && strings.Contains(refusalText(got), "campi di un record collegato") {
		*want = *got
	}
}

// undeclaredRefused is our refusal of an argument the recording ignores, when it is that one.
func undeclaredRefused(want, got *answer) {
	if !want.IsError && strings.Contains(toldBy(got), "non è accettato qui") {
		*want = *got
	}
}

// anyOrder leaves to compare that the same records are listed.
func anyOrder(want, got *answer) {
	for _, side := range []*answer{want, got} {
		for _, page := range answers(side) {
			items, _ := page["items"].([]any)
			slices.SortFunc(items, func(a, b any) int {
				one, _ := a.(map[string]any)
				other, _ := b.(map[string]any)
				return strings.Compare(fmt.Sprint(one["id"]), fmt.Sprint(other["id"]))
			})
		}
	}
}

// foundEscaped takes from ours the two records whose text says D'Amico, stored D&#039;Amico.
func foundEscaped(_, got *answer) {
	for _, found := range answers(got) {
		results, _ := found["results"].([]any)
		found["results"] = slices.DeleteFunc(results, func(result any) bool {
			hit, _ := result.(map[string]any)
			escaped := hit["type"] == "note" && hit["title"] == "Cita un cliente" || hit["type"] == "task" && hit["title"] == "Chiamare Àgorà"
			if count, _ := found["count"].(json.Number).Int64(); escaped {
				found["count"] = json.Number(strconv.FormatInt(count-1, 10))
			}
			return escaped
		})
	}
}

// answeredInstead takes our answer where the recording refused; TestHistoryGoesAllTheWayBack says what it
// holds.
func answeredInstead(want, got *answer) {
	if want.IsError && !got.IsError {
		*want = *got
	}
}
