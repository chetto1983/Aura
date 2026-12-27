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

// difference is one way the service answers otherwise than Relaticle, on purpose.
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

// accepted is the one list of differences from Relaticle. Whatever is not here is a defect.
var accepted = []difference{
	{reason: "ids are made at each installation", files: []string{"new/*"}, settle: idsAside},
	{reason: "R13: the words of a refusal are ours", files: []string{"records/*", "filters/*", "overview/*"}, settle: ourRefusal},
	{reason: "R13, R16: the explanatory texts of a schema are ours", files: []string{"records/schema-*", "new/schema-*"}, settle: ourSchemaTexts},
	{reason: "R14: no conditions on a related record's fields", files: []string{"records/schema-*", "new/schema-*"}, settle: noRelatedConditions},
	{reason: "R14: a condition on a related record's fields is refused", files: []string{"filters/left-out-*"}, settle: relatedConditionRefused},
	{reason: "spec, anti-goals: an argument nobody declared is refused, not ignored", settle: undeclaredRefused,
		files: []string{"account/argument-nobody-declared", "filters/search-argument-nobody-declared",
			"records/get-argument-nobody-declared", "records/schema-argument-nobody-declared", "overview/*-argument-nobody-declared"}},
	{reason: "R10: a choice sorts in the order of its options", files: []string{"records/sort-choice-that-was-moved"}, settle: anyOrder},
	{reason: "R11: a search finds what HTML stores escaped", files: []string{"filters/search-apostrophe", "filters/search-apostrophe-of-a-text"}, settle: foundEscaped},
	{reason: "R23: deals of stages that are gone are one row, with no id in its name", settle: stagesThatAreGone,
		files: []string{"overview/pipeline-*", "overview/summary-*"}},
	{reason: "R23: a choice whose option is gone is not called by its id", settle: goneOptionsNamed,
		files: []string{"records/*", "filters/*"}},
	{reason: "R7: sums are exact to the cent", files: []string{"overview/pipeline-*"}, settle: toTheCent},
	{reason: "R8: pipeline rows of one count have an order of ours", files: []string{"overview/pipeline-*"}, settle: rowsInOurOrder},
	{reason: "R9: the pipeline's days are the person's", settle: ourAnswer,
		files: []string{"overview/pipeline-of-a-day-in-rome", "overview/pipeline-of-the-next-day-in-rome"}},
	{reason: "spec 8: the history goes further back than 30 days", files: []string{"overview/history-of-thirty-one-days"}, settle: answeredInstead},
}

// failureText is what a tool says when the fault is not the caller's.
const failureText = "Il CRM non è riuscito a rispondere, riprova tra poco."

// refusalText is what a refusal says, empty when the answer is none or the fault is not the caller's.
func refusalText(a *answer) string {
	object, _ := a.Value.(map[string]any)
	blocks, _ := object["content"].([]any)
	if !a.IsError || len(blocks) != 1 {
		return ""
	}
	said, _ := blocks[0].(map[string]any)
	text, _ := said["text"].(string)
	if text == failureText {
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
	}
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

// toTheCent rounds Relaticle's sums of floating-point numbers, 4273.299999999999, to the cent.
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

// relatedConditionRefused is our refusal of a filter Relaticle takes, when it is that one.
func relatedConditionRefused(want, got *answer) {
	if !want.IsError && strings.Contains(refusalText(got), "campi di un record collegato") {
		*want = *got
	}
}

// undeclaredRefused is our refusal of an argument Relaticle ignored, when it is that one.
func undeclaredRefused(want, got *answer) {
	if !want.IsError && strings.Contains(refusalText(got), "non è accettato qui") {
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

// answeredInstead takes our answer where Relaticle refused; TestHistoryGoesAllTheWayBack says what it
// holds.
func answeredInstead(want, got *answer) {
	if want.IsError && !got.IsError {
		*want = *got
	}
}
