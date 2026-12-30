//go:build db_integration

package crmserver_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// An argument nobody declared is one the agent believes was obeyed.
func TestEveryToolRefusesAnArgumentItDoesNotDeclare(t *testing.T) {
	t.Parallel()
	s, recording := recordedService(t)
	person := recording.People[0].Email
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:   s.url + "/mcp",
		HTTPClient: &http.Client{Transport: bearer(s.tokens[person])},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil || len(listed.Tools) == 0 {
		t.Fatal(listed, err)
	}
	for _, tool := range listed.Tools {
		t.Run(tool.Name, func(t *testing.T) {
			raw, err := json.Marshal(tool.InputSchema)
			if err != nil {
				t.Fatal(err)
			}
			var declared struct{ Properties map[string]any }
			if err := json.Unmarshal(raw, &declared); err != nil {
				t.Fatal(err)
			}
			// A null is refused too: it is the name that was not understood.
			for _, arguments := range []string{`{"nessuno":1}`, `{"nessuno":null}`} {
				refused, said := s.call(t, person, tool.Name, arguments)
				if !refused || !strings.Contains(said, "nessuno non è accettato qui") {
					t.Fatalf("%s: refused %t, %.200q", arguments, refused, said)
				}
				names := strings.Join(slices.Sorted(maps.Keys(declared.Properties)), ", ")
				if names == "" && !strings.Contains(said, "non accetta argomenti") ||
					names != "" && !strings.Contains(said, "Accettati: "+names+".") {
					t.Errorf("%q does not name what is accepted: %q", said, names)
				}
			}
		})
	}
}
