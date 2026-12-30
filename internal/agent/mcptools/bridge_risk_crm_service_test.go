package mcptools

import (
	"slices"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm/crmserver"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// servedCRMTools is the tool list of the CRM service of this commit.
func servedCRMTools(t *testing.T) []*sdkmcp.Tool {
	t.Helper()
	ours, theirs := sdkmcp.NewInMemoryTransports()
	served, err := crmserver.NewMCP(nil).Connect(t.Context(), theirs, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = served.Close() }()
	session, err := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), ours, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	var tools []*sdkmcp.Tool
	for tool, err := range session.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		tools = append(tools, tool)
	}
	return tools
}

// What each tool of the CRM is to Aura, from its own annotations: reads never ask, what the team can
// change back runs, and the five deletes stop the turn for a card, because nobody can restore a record
// from MCP or the cockpit. A delete's title heads that card.
func TestCrmNeedsNoTable(t *testing.T) {
	policy := recipePolicy(t, mcpmanager.CRMServerName)
	if policy.recipeSource != mcp.SourceRecipeCRM || !policy.identityScoped {
		t.Fatalf("a crm mount's policy is source %q identity-scoped %v", policy.recipeSource, policy.identityScoped)
	}
	if _, ok := authoritativeRecipeActions[mcp.SourceRecipeCRM]; ok || trustedRecipeActions[mcp.SourceRecipeCRM] != nil {
		t.Error("the CRM has a table of its own again")
	}
	want := map[mcpActionClass][]string{
		mcpActionRead: {
			"aggregate-opportunities-tool", "get-company-tool", "get-crm-schema-tool", "get-crm-summary-tool",
			"get-note-tool", "get-opportunity-tool", "get-people-tool", "get-task-tool", "list-activity-tool",
			"list-companies-tool", "list-notes-tool", "list-opportunities-tool", "list-people-tool", "list-tasks-tool",
			"search", "who-ami-tool",
		},
		mcpActionMutate: {
			"attach-note-to-entities-tool", "attach-task-to-entities-tool", "create-company-tool", "create-note-tool",
			"create-opportunity-tool", "create-people-tool", "create-task-tool", "create-upload-url",
			"detach-note-from-entities-tool", "detach-task-from-entities-tool", "update-company-tool", "update-note-tool",
			"update-opportunity-tool", "update-people-tool", "update-task-tool", "upload-file",
		},
		mcpActionDestructive: {
			"delete-company-tool", "delete-note-tool", "delete-opportunity-tool", "delete-people-tool", "delete-task-tool",
		},
	}
	got := map[mcpActionClass][]string{}
	for _, tool := range servedCRMTools(t) {
		class := mcpActionRead
		switch mutating, destructive := mcpToolRisk(policy, tool); {
		case destructive:
			class = mcpActionDestructive
			if !strings.HasPrefix(declaredTitle(tool), "Elimina un") {
				t.Errorf("%s is called %q on its card", tool.Name, declaredTitle(tool))
			}
		case mutating:
			class = mcpActionMutate
		}
		got[class] = append(got[class], tool.Name)
	}
	for class, names := range want {
		if sorted := slices.Sorted(slices.Values(got[class])); !slices.Equal(sorted, names) {
			t.Errorf("class %d:\n got %v\nwant %v", class, sorted, names)
		}
	}
}

// The email tools of the CRM before this one were dropped by name. The service has none, so every tool
// it serves reaches the agent.
func TestTheCRMHidesNoTool(t *testing.T) {
	served := servedCRMTools(t)
	if visible := visibleTools(mcp.SourceRecipeCRM, served); len(hiddenTools[mcp.SourceRecipeCRM]) != 0 || len(visible) != len(served) {
		t.Fatalf("hidden %v, %d visible of %d", hiddenTools[mcp.SourceRecipeCRM], len(visible), len(served))
	}
}
