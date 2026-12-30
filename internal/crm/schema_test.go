package crm

import (
	"encoding/json"
	"slices"
	"testing"
)

// The example of a field to choose from is a value the field takes.
func TestTheExampleOfAChoiceIsOneOfItsOwn(t *testing.T) {
	t.Parallel()
	company, _ := EntityOf("company")
	some := []option{{ID: "1", Name: "Prima"}, {ID: "2", Name: "Seconda"}}
	for kind, want := range map[string]string{
		"select": `"Prima"`, "radio": `"Prima"`, "toggle-buttons": `"Prima"`,
		"multi-select": `["Prima"]`, "checkbox-list": `["Prima"]`,
		"tags-input": `["priority","customer"]`,
	} {
		if got, _ := json.Marshal(described(company, field{Type: kind, Options: some}).Example); string(got) != want {
			t.Errorf("the example of a %s is %s, want %s", kind, got, want)
		}
	}
	for _, kind := range []string{"select", "multi-select"} {
		if got := described(company, field{Type: kind}).Example; got != nil {
			t.Errorf("a %s without options has the example %v", kind, got)
		}
	}
}

// What the list tools say they take beside a record is what they take.
func TestIncludesAreTaken(t *testing.T) {
	t.Parallel()
	for _, e := range Entities() {
		rows, lists := e.Includes()
		if len(rows) == 0 || len(lists) == 0 || len(rows)+len(lists) != len(e.relations) {
			t.Errorf("%s: %v and %v are not all its relations", e.Type, rows, lists)
		}
		for _, name := range slices.Concat(rows, lists) {
			if _, taken := e.include(name, false); taken != slices.Contains(rows, name) {
				t.Errorf("%s: a list takes %s: %t", e.Type, name, taken)
			}
			_, counted := e.include(name+"Count", false)
			if _, taken := e.include(name, true); !taken || !counted {
				t.Errorf("%s: one record takes %s: %t, a list its count: %t", e.Type, name, taken, counted)
			}
		}
	}
}
