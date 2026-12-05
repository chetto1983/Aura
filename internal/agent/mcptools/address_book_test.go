package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// gofer answers search_contacts with answer and records the arguments it was called with.
func gofer(t *testing.T, policy bridgePolicy, answer string) (*MountedServer, *[]map[string]any) {
	t.Helper()
	tool := mustTool(addressBookTool, "", nil, nil)
	srv, server := newInMemoryMounted(t, tool)
	var calls []map[string]any
	server.AddTool(tool, func(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		var args map[string]any
		_ = json.Unmarshal(req.Params.Arguments, &args)
		calls = append(calls, args)
		return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: answer}}}, nil
	})
	srv.trackBridgedTools(bridgeToolsWithPolicy("mail", srv, []*sdkmcp.Tool{tool}, time.Second, policy))
	return srv, &calls
}

// The answer measured on Gofer 0.25.0-aura.4: a field left out when empty.
const goferAnswer = `{"contacts":[
 {"id":"c1","name":"Rubrica Uno","emails":[{"value":"rubrica.uno@aura.test"},{"value":""}],
  "phones":[{"value":"+39 011 555 0101"}],"organization":"Alfa","title":"Buyer","stored_in":"google"},
 {"id":"c2","name":"Rubrica Senza Email","stored_in":"google"}]}`

func TestAddressBookSearchesTheMailMount(t *testing.T) {
	srv, calls := gofer(t, recipePolicy(t, mcpmanager.MailServerName), goferAnswer)
	book := NewAddressBook(func() *MountedServer { return srv })

	got, err := book.Search(context.Background(), "  rubrica ")
	if err != nil {
		t.Fatal(err)
	}
	want := []mcp.AddressContact{
		{ID: "c1", Name: "Rubrica Uno", Emails: []string{"rubrica.uno@aura.test"},
			Phones: []string{"+39 011 555 0101"}, Organization: "Alfa", Title: "Buyer"},
		{ID: "c2", Name: "Rubrica Senza Email", Emails: []string{}, Phones: []string{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("contacts = %#v, want %#v", got, want)
	}
	if wantArgs := []map[string]any{{"query": "rubrica", "limit": float64(addressBookLimit)}}; !reflect.DeepEqual(*calls, wantArgs) {
		t.Fatalf("calls = %v, want %v", *calls, wantArgs)
	}
}

func TestAddressBookRefusesBeforeTheCall(t *testing.T) {
	mail, calls := gofer(t, recipePolicy(t, mcpmanager.MailServerName), goferAnswer)
	other, otherCalls := gofer(t, recipePolicy(t, mcpmanager.CRMServerName), goferAnswer)
	for _, c := range []struct {
		name  string
		host  func() *MountedServer
		query string
		want  error
	}{
		{"no host func", nil, "a", mcp.ErrAddressBookUnavailable},
		{"nothing mounted", func() *MountedServer { return nil }, "a", mcp.ErrAddressBookUnavailable},
		{"another recipe on the name", func() *MountedServer { return other }, "a", mcp.ErrAddressBookUnavailable},
		{"empty", func() *MountedServer { return mail }, " \t", mcp.ErrAddressBookQuery},
		{"overlong", func() *MountedServer { return mail }, strings.Repeat("è", addressBookQueryMaxRunes+1), mcp.ErrAddressBookQuery},
	} {
		if _, err := NewAddressBook(c.host).Search(context.Background(), c.query); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
	if len(*calls)+len(*otherCalls) != 0 {
		t.Fatalf("a refused search reached Gofer: %v %v", *calls, *otherCalls)
	}
	if _, err := NewAddressBook(func() *MountedServer { return mail }).Search(context.Background(), strings.Repeat("è", addressBookQueryMaxRunes)); err != nil {
		t.Fatalf("a query of exactly the bound: %v", err)
	}
}

func TestAddressBookRefusesAnUnreadableAnswer(t *testing.T) {
	for _, answer := range []string{`say what to look for in query`, `{"items":[]}`, `{"contacts":{"id":"x"}}`} {
		srv, _ := gofer(t, recipePolicy(t, mcpmanager.MailServerName), answer)
		if _, err := NewAddressBook(func() *MountedServer { return srv }).Search(context.Background(), "a"); !errors.Is(err, mcp.ErrAddressBookUnreadable) {
			t.Errorf("%q: err = %v, want unreadable", answer, err)
		}
	}
	srv, _ := gofer(t, recipePolicy(t, mcpmanager.MailServerName), `{"contacts":[]}`)
	got, err := NewAddressBook(func() *MountedServer { return srv }).Search(context.Background(), "nessuno")
	if err != nil || len(got) != 0 || got == nil {
		t.Fatalf("no match = %#v, %v; want an empty list", got, err)
	}
}
