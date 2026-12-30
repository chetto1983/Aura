//go:build db_integration

package crmserver_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// phones is the custom fields of a row or a call with these numbers.
func phones(numbers ...string) string {
	return `"custom_fields":{"phone_number":["` + strings.Join(numbers, `","`) + `"]}`
}

// A person has an office number and a mobile: an import adds the second, either finds them, and a sixth
// is refused.
func TestAPersonHasMoreThanOnePhone(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	const office, mobile = "+390276540001", "+393357654001"
	id := c.saved(http.StatusCreated, "people", "due@numeri.example", `"name":"Due Numeri",`+
		`"custom_fields":{"emails":["due@numeri.example"],"phone_number":["`+office+`"]}`)
	if got := c.saved(http.StatusOK, "people", "due@numeri.example", `"name":"Due Numeri",`+phones("335 7654001")); got != id {
		t.Fatalf("%s and %s are one person", id, got)
	}
	if kept, want := c.value(id, "phone_number", "json_value"), `["`+office+`","`+mobile+`"]`; kept != want {
		t.Errorf("%s are kept, want %s", kept, want)
	}
	for _, number := range []string{office, mobile} {
		said := c.ok("list-people-tool", `{"filter":{"custom_fields":{"phone_number":{"$has_any":["`+number+`"]}}}}`)
		if !strings.Contains(said, id) {
			t.Errorf("%s does not find them: %s", number, said)
		}
		if said := c.ok("search", `{"query":"`+number+`"}`); !strings.Contains(said, id) {
			t.Errorf("a search for %s does not find them: %s", number, said)
		}
	}
	list := func(n int) string {
		var all []string
		for i := range n {
			all = append(all, fmt.Sprintf("+39027654100%d", i))
		}
		return `{"id":"` + id + `",` + phones(all...) + `}`
	}
	c.ok("update-people-tool", list(5))
	c.refused("update-people-tool", list(6), "Telefono: prende al massimo 5 valori, non 6.")
}
