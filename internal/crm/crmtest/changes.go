//go:build db_integration || crm_oracle

package crmtest

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Change is one row that a write made, altered or took away, as a scenario's file keeps it. A row made
// or taken away has all its columns but the null ones; an altered one those that differ, nulls included.
type Change struct {
	Table  string         `json:"table"`
	Change string         `json:"change"`
	ID     any            `json:"id"`
	Before map[string]any `json:"before,omitempty"`
	After  map[string]any `json:"after,omitempty"`
}

// The three things that can happen to a row.
const (
	Created = "created"
	Altered = "changed"
	Deleted = "deleted"
)

// Snapshot is every row of the 18 tables, by table and id, each as Postgres writes it in JSON.
type Snapshot map[string]map[string]string

// jsonColumns are the columns of the 18 tables that hold JSON.
var jsonColumns = map[string]string{
	"users":                 "ai_preferences notification_preferences",
	"workspaces":            "onboarding_context ai_settings",
	"custom_field_sections": "settings",
	"custom_fields":         "validation_rules settings",
	"custom_field_options":  "settings",
	"custom_field_values":   "json_value",
	"activity_log":          "attribute_changes properties",
	"media":                 "manipulations custom_properties generated_conversions responsive_images",
}

// TakeSnapshot reads the 18 tables. It stops at a JSON null, which in a row's JSON looks like no value.
func TakeSnapshot(t testing.TB, db DB) Snapshot {
	t.Helper()
	snapshot := make(Snapshot, len(Tables))
	for _, table := range Tables {
		nulls := []string{"false"}
		for column := range strings.FieldsSeq(jsonColumns[table]) {
			nulls = append(nulls, "coalesce(json_typeof(r."+column+"::json) = 'null', false)")
		}
		rows := map[string]string{}
		for _, row := range query[struct {
			ID, Row string
			Null    bool
		}](t, db, "SELECT id::text, row_to_json(r)::text, "+strings.Join(nulls, " OR ")+" FROM "+table+" r") {
			if row.Null {
				t.Fatalf("a row of %s holds a JSON null: %.900s", table, row.Row)
			}
			rows[row.ID] = row.Row
		}
		snapshot[table] = rows
	}
	return snapshot
}

// Changes says what differs between two snapshots, in the order of Tables. Inside a table the rows with a
// number for an id come in its order, which is the one they were written in, and the others in that of
// their content, because ids made in one millisecond are in no order. Names marks the new ids in the
// resulting order.
func Changes(t testing.TB, before, after Snapshot, names *Names) []Change {
	t.Helper()
	all := []Change{}
	for _, table := range Tables {
		found := []Change{}
		ids := maps.Clone(before[table])
		maps.Copy(ids, after[table])
		for id := range ids {
			if was, is := before[table][id], after[table][id]; was != is {
				found = append(found, change(t, table, id, was, is))
			}
		}
		slices.SortFunc(found, func(a, b Change) int {
			x, xNumber := a.ID.(int64)
			y, yNumber := b.ID.(int64)
			if xNumber && yNumber {
				return cmp.Compare(x, y)
			}
			return bytes.Compare(names.sortKey(t, a), names.sortKey(t, b))
		})
		for _, one := range found {
			all = append(all, names.markChange(one))
		}
	}
	return all
}

func change(t testing.TB, table, id, was, is string) Change {
	t.Helper()
	found := Change{Table: table, Change: Altered, ID: id, Before: row(t, table, was), After: row(t, table, is)}
	if number, err := strconv.ParseInt(id, 10, 64); err == nil {
		found.ID = number
	}
	switch {
	case was == "":
		found.Change = Created
		dropNulls(found.After)
	case is == "":
		found.Change = Deleted
		dropNulls(found.Before)
	default:
		for column, value := range found.Before {
			if bytes.Equal(canonical(t, value), canonical(t, found.After[column])) {
				delete(found.Before, column)
				delete(found.After, column)
			}
		}
	}
	return found
}

func dropNulls(columns map[string]any) {
	maps.DeleteFunc(columns, func(_ string, value any) bool { return value == nil })
}

// row reads a row without its id, its numbers as they are written. An empty text is no row.
func row(t testing.TB, table, text string) map[string]any {
	t.Helper()
	if text == "" {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(text)))
	decoder.UseNumber()
	var columns map[string]any
	if err := decoder.Decode(&columns); err != nil {
		t.Fatalf("a row of %s: %v", table, err)
	}
	delete(columns, "id")
	return columns
}

// canonical is a value's JSON with the names of an object sorted.
func canonical(t testing.TB, value any) []byte {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return text
}
