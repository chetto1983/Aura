package agui

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// specTool is a registered tool reduced to its spec, which is all the policy form reads.
type specTool tools.Spec

func (s specTool) Spec() tools.Spec { return tools.Spec(s) }

func (specTool) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	return tools.ToolResult{}, nil
}

type registeredTools []tools.Tool

func (r registeredTools) All() []tools.Tool { return r }

func actionSchema(actions ...string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type":       "object",
		"properties": map[string]any{"action": map[string]any{"type": "string", "enum": actions}},
	})
	return raw
}

func TestPolicyToolsListEveryToolWithTheActionsTheGatewayReads(t *testing.T) {
	s := NewServer(nil, nil, ServerConfig{})
	s.SetPolicyTools(registeredTools{
		specTool{Name: "web_search", Summary: "Search the web."},
		specTool{Name: "calendar__send_email", Summary: "Send an email.", Parameters: json.RawMessage(`{"type":"object","properties":{"accountId":{"type":"string"}}}`)},
		specTool{Name: "skill", Summary: "Use a skill.", Parameters: actionSchema("list", "info", "use")},
		specTool{Name: "board", Summary: "The work board.", Multiplexed: true, Parameters: actionSchema("list", "delete")},
		specTool{Name: "swarm_spawn", Summary: "Spawn workers.", Multiplexed: true, Parameters: json.RawMessage(`{"type":"object"}`)},
	})
	rec := policyRequest(t, s, http.MethodGet, "/api/approvals/policies/tools", "", policyOwner)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	var got []policyToolItem
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body %s: %v", rec.Body, err)
	}
	want := []policyToolItem{
		{Name: "board", Summary: "The work board.", Actions: []string{"list", "delete"}},
		{Name: "calendar__send_email", Summary: "Send an email."},
		{Name: "skill", Summary: "Use a skill."},
		{Name: "swarm_spawn", Summary: "Spawn workers."},
		{Name: "web_search", Summary: "Search the web."},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tools = %+v\nwant   %+v", got, want)
	}
}

func TestListPolicyToolsTitle(t *testing.T) {
	s := NewServer(nil, nil, ServerConfig{})
	s.SetPolicyTools(registeredTools{
		specTool{Name: "mail__send_message", Summary: "Send.", Title: "Send a message"},
		specTool{Name: "web_search", Summary: "Search."},
	})
	rec := policyRequest(t, s, http.MethodGet, "/api/approvals/policies/tools", "", policyOwner)
	var got []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got) != 2 {
		t.Fatalf("body %s: %v", rec.Body, err)
	}
	if got[0]["title"] != "Send a message" {
		t.Errorf("title = %v, want the declared one", got[0]["title"])
	}
	if _, present := got[1]["title"]; present {
		t.Errorf("a tool without a title carries the key: %v", got[1])
	}
}

// A step of a background job is named after its server, in the words of the connectors' page.
func TestListPolicyToolsServerName(t *testing.T) {
	s := NewServer(nil, nil, ServerConfig{})
	s.SetPolicyTools(registeredTools{
		specTool{Name: "docs__read", MCPServer: "docs"},
		specTool{Name: "gone__read", MCPServer: "gone"},
		specTool{Name: "sheets__run", MCPServer: "sheets"},
		specTool{Name: "web_search"},
	})
	read := func() map[string]any {
		t.Helper()
		rec := policyRequest(t, s, http.MethodGet, "/api/approvals/policies/tools", "", policyOwner)
		var got []struct {
			Name   string `json:"name"`
			Server any    `json:"server"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("body %s: %v", rec.Body, err)
		}
		names := map[string]any{}
		for _, item := range got {
			names[item.Name] = item.Server
		}
		return names
	}
	if got := read(); got["docs__read"] != nil {
		t.Fatalf("without the connectors' board a server has a name: %v", got)
	}

	entry, _ := mcpmanager.LookupCatalogSource("recipe:gridcraft")
	if entry.Title.IT == "" {
		t.Fatal("the bundled recipe has no words")
	}
	s.SetGovernanceProviders(GovernanceProviders{MCP: &scriptedMCPBoard{
		doc: mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
			"docs": {}, "sheets": {Source: "recipe:gridcraft"},
		}},
		titles: map[string]string{"docs": "Docs of Mine"},
	}})
	want := map[string]any{
		"docs__read":  map[string]any{"it": "Docs of Mine", "en": "Docs of Mine"},
		"gone__read":  nil,
		"sheets__run": map[string]any{"it": entry.Title.IT, "en": entry.Title.EN},
		"web_search":  nil,
	}
	if got := read(); !reflect.DeepEqual(got, want) {
		t.Fatalf("server names = %v\nwant %v", got, want)
	}
}

func TestPolicyToolsAnswer503Unwired(t *testing.T) {
	s := NewServer(nil, nil, ServerConfig{})
	if rec := policyRequest(t, s, http.MethodGet, "/api/approvals/policies/tools", "", policyOwner); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET unwired = %d, want 503", rec.Code)
	}
}
