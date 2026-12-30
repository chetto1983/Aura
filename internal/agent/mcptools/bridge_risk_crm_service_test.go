package mcptools

import (
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm/crmserver"
)

// The Go CRM declares on its tools what the table says of Relaticle's: with Aura's classifier and no table,
// each tool it serves gets the table's answer, so that the table can go at the cutover.
func TestCrmAnnotations(t *testing.T) {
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

	seen := map[mcpActionClass]int{}
	for tool, err := range session.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		class, listed := crmRecipeActions[tool.Name]
		if !listed {
			t.Errorf("%s is not in the CRM's table", tool.Name)
			continue
		}
		seen[class]++
		mutating, destructive := classifyToolRisk(bridgePolicy{}, tool)
		wantMutating, wantDestructive := tableToolRisk(crmRecipeActions, tool.Name)
		if mutating != wantMutating || destructive != wantDestructive {
			t.Errorf("%s: its annotations give mutating %t destructive %t, the table %t %t", tool.Name, mutating, destructive, wantMutating, wantDestructive)
		}
	}
	// Creates, updates, attaches, detaches and the two that store a file; deletes.
	if seen[mcpActionMutate] != 16 || seen[mcpActionDestructive] != 5 || seen[mcpActionRead] == 0 {
		t.Errorf("the service serves %v by class", seen)
	}
}
