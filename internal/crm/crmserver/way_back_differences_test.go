//go:build crm_oracle && db_integration

package crmserver_test

import (
	"cmp"
	"encoding/json"
	"html"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// onTheWayBack are the accepted differences that only the rows Go wrote on the way back show: in the
// one list of differences_test.go a replay would call them unused. The rows are asked for what tells
// each case apart, so that an entry excuses no more than its rule says.
func onTheWayBack(t *testing.T, pool *pgxpool.Pool, queries map[string]string) []difference {
	stored := storedIn(t, pool)
	var list []difference
	for name, query := range queries {
		list = append(list, difference{reason: "R11: Go searches the text, not its markup, and finds what HTML stores escaped",
			files: []string{name}, settle: searchedAsText(stored, query)})
	}
	return append(list,
		difference{reason: "W81: a record answers every active field empty, one made after it included, where Relaticle leaves it out",
			files: []string{everyAnswer}, settle: emptyFieldsOfOurs},
		difference{reason: "each server signs the link to a file its own way", files: []string{everyAnswer}, settle: signaturesAside},
		difference{reason: "R7: sums are exact to the cent", files: []string{"overview/summary-*"}, settle: summaryToTheCent},
		difference{reason: "W56: a formatted text in the history keeps its words apart",
			files: []string{"overview/written-history-note-*", "overview/written-history-task-*"}, settle: changesAsRuled(wordsApart)},
		difference{reason: "W57: a plain text in the history is shown as it was written",
			files: []string{"overview/written-history-company-*"}, settle: changesAsRuled(tagsAndAll)},
		difference{reason: "tags of one rank come in no order", files: []string{"records/schema-company"}, settle: tagsByRank(t, pool)},
	)
}

// everyAnswer is the name of any question of the way back, as folder and name.
const everyAnswer = "*/*"

// emptyFieldsOfOurs drops from Go's answer a custom field that is empty there, null or [], and that
// Relaticle's record does not have (W81). Never the reverse, never a field with a value.
func emptyFieldsOfOurs(want, got *answer) { dropEmptyFields(want.Value, got.Value) }

func dropEmptyFields(theirs, ours any) {
	switch ours := ours.(type) {
	case map[string]any:
		their, _ := theirs.(map[string]any)
		for key, value := range ours {
			fields, isObject := value.(map[string]any)
			kept, isThere := their[key].(map[string]any)
			if key == "custom_fields" && isObject && isThere {
				for code, field := range fields {
					list, isList := field.([]any)
					isEmpty := field == nil || isList && len(list) == 0
					if _, has := kept[code]; !has && isEmpty {
						delete(fields, code)
					}
				}
			}
			dropEmptyFields(their[key], value)
		}
	case []any:
		their, _ := theirs.([]any)
		for i := range min(len(their), len(ours)) {
			dropEmptyFields(their[i], ours[i])
		}
	}
}

var signature = regexp.MustCompile(`\?expires=\d+(&amp;|&)signature=[0-9a-f]{64}`)

// signaturesAside reads the links of the two servers as one: each signs with its own scheme, at its own moment.
func signaturesAside(want, got *answer) {
	want.Value, got.Value = unsignedValue(want.Value), unsignedValue(got.Value)
}

func unsignedValue(value any) any {
	switch value := value.(type) {
	case string:
		return signature.ReplaceAllString(value, "?signed")
	case []any:
		for i := range value {
			value[i] = unsignedValue(value[i])
		}
	case map[string]any:
		for key := range value {
			value[key] = unsignedValue(value[key])
		}
	}
	return value
}

// storedIn is the formatted texts of a record, as the rows hold them.
func storedIn(t *testing.T, pool *pgxpool.Pool) func(id string) string {
	return func(id string) string {
		var text string
		if err := pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(v.text_value, ' '), '') FROM custom_field_values v
			JOIN custom_fields f ON f.id = v.custom_field_id WHERE v.entity_id = $1 AND f.type = 'rich-editor'`, id).Scan(&text); err != nil {
			t.Fatal(err)
		}
		return text
	}
}

var tag = regexp.MustCompile(`<[^>]*>`)

func holds(text, query string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(query))
}

// searchedAsText drops the hits that only one side can have: Relaticle's of a formatted text whose
// markup or escapes hold the query and whose words do not, and Go's of one whose words hold it behind
// an escape. A kind cut at the limit on both sides then shows Go others at its end, which are cut too.
func searchedAsText(stored func(string) string, query string) func(want, got *answer) {
	read := func(hit any) (kind, id, title, raw, words string) {
		found, _ := hit.(map[string]any)
		kind, _ = found["type"].(string)
		url, _ := found["url"].(string)
		title, _ = found["title"].(string)
		id = url[max(len(url)-26, 0):]
		raw = stored(id)
		return kind, id, title, raw, html.UnescapeString(tag.ReplaceAllString(raw, ""))
	}
	return func(want, got *answer) {
		ours := answers(got)
		for i, theirs := range answers(want) {
			if i >= len(ours) {
				return
			}
			wanted, _ := theirs["results"].([]any)
			gotten, _ := ours[i]["results"].([]any)
			ids := func(hits []any) map[string]bool {
				found := map[string]bool{}
				for _, hit := range hits {
					_, id, _, _, _ := read(hit)
					found[id] = true
				}
				return found
			}
			inOurs, inTheirs := ids(gotten), ids(wanted)
			wanted = slices.DeleteFunc(wanted, func(hit any) bool {
				_, id, title, raw, words := read(hit)
				return !inOurs[id] && !holds(title, query) && holds(raw, query) && !holds(words, query)
			})
			gotten = slices.DeleteFunc(gotten, func(hit any) bool {
				_, id, _, raw, words := read(hit)
				return !inTheirs[id] && holds(words, query) && !holds(raw, query)
			})
			truncated, _ := theirs["truncated"].(map[string]any)
			room := map[string]int{}
			for _, hit := range wanted {
				kind, _, _, _, _ := read(hit)
				room[kind]++
			}
			gotten = slices.DeleteFunc(gotten, func(hit any) bool {
				kind, _, _, _, _ := read(hit)
				if truncated[kind] != true {
					return false
				}
				room[kind]--
				return room[kind] < 0
			})
			theirs["results"], ours[i]["results"] = wanted, gotten
			theirs["count"] = json.Number(strconv.Itoa(len(wanted)))
			ours[i]["count"] = json.Number(strconv.Itoa(len(gotten)))
		}
	}
}

// summaryToTheCent rounds Relaticle's sums of floating-point numbers in a summary.
func summaryToTheCent(want, _ *answer) {
	cents := func(of map[string]any) {
		for _, name := range []string{"total_amount", "total_pipeline_value"} {
			if sum, ok := of[name].(json.Number); ok {
				if exact, ok := new(big.Rat).SetString(sum.String()); ok {
					of[name] = json.Number(exact.FloatString(2))
				}
			}
		}
	}
	for _, found := range answers(want) {
		deals, _ := found["opportunities"].(map[string]any)
		cents(deals)
		for _, stage := range members(deals, "by_stage") {
			cents(stage)
		}
	}
}

// changesAsRuled takes our text of a change of the history where ruled says it is theirs, written our way.
func changesAsRuled(ruled func(field, theirs, ours string) bool) func(want, got *answer) {
	return func(want, got *answer) {
		ours := answers(got)
		for i, found := range answers(want) {
			if i >= len(ours) {
				return
			}
			theirItems, _ := found["items"].([]any)
			ourItems, _ := ours[i]["items"].([]any)
			for n := range min(len(theirItems), len(ourItems)) {
				theirSave, _ := theirItems[n].(map[string]any)
				ourSave, _ := ourItems[n].(map[string]any)
				theirChanges, _ := theirSave["changes"].([]any)
				ourChanges, _ := ourSave["changes"].([]any)
				for k := range min(len(theirChanges), len(ourChanges)) {
					one, _ := theirChanges[k].(map[string]any)
					other, _ := ourChanges[k].(map[string]any)
					field, _ := one["field"].(string)
					for _, side := range []string{"old", "new"} {
						theirs, said := one[side].(string)
						mine, saidToo := other[side].(string)
						if said && saidToo && ruled(field, theirs, mine) {
							one[side] = mine
						}
					}
				}
			}
		}
	}
}

// formattedFields are the history's names of the formatted texts of a note and a task.
var formattedFields = []string{"Testo", "Descrizione"}

func wordsApart(field, theirs, ours string) bool {
	return slices.Contains(formattedFields, field) && len(strings.Fields(ours)) > len(strings.Fields(theirs)) &&
		strings.ReplaceAll(ours, " ", "") == strings.ReplaceAll(theirs, " ", "")
}

func tagsAndAll(field, theirs, ours string) bool {
	return !slices.Contains(formattedFields, field) && tag.MatchString(ours) && tag.ReplaceAllString(ours, "") == theirs
}

// tagsByRank puts the tags of both sides in the order of their rank, then their label.
func tagsByRank(t *testing.T, pool *pgxpool.Pool) func(want, got *answer) {
	rank := func(option any) (int, string) {
		one, _ := option.(map[string]any)
		id, _ := one["id"].(string)
		label, _ := one["label"].(string)
		var order int
		if err := pool.QueryRow(t.Context(), "SELECT coalesce(sort_order, 0) FROM custom_field_options WHERE id = $1", id).Scan(&order); err != nil {
			t.Fatal(err)
		}
		return order, label
	}
	return func(want, got *answer) {
		for _, side := range []*answer{want, got} {
			for _, found := range answers(side) {
				tags := members(found, "custom_fields")["etichette"]
				options, _ := tags["options"].([]any)
				slices.SortFunc(options, func(a, b any) int {
					first, one := rank(a)
					second, other := rank(b)
					return cmp.Or(cmp.Compare(first, second), strings.Compare(one, other))
				})
			}
		}
	}
}
