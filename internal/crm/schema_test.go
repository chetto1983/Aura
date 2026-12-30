package crm

import (
	"encoding/json"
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

// Each name the tools advertise is taken as it is written: a name they only spoke of was sent, and refused.
func TestIncludesAreTaken(t *testing.T) {
	t.Parallel()
	for _, e := range Entities() {
		for _, single := range []bool{false, true} {
			names := e.Includes(single)
			if len(names) != len(e.relations) {
				t.Errorf("%s, single %t: %v are not all its relations", e.Type, single, names)
			}
			for _, name := range names {
				if _, taken := e.include(name, single); !taken {
					t.Errorf("%s, single %t: %s is advertised and refused", e.Type, single, name)
				}
			}
		}
	}
}
