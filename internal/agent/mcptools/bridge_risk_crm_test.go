package mcptools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// pinnedCRMTools is Relaticle's tools/list as the pinned docker/aura-crm image serves it to an Aura
// token: the 39 record tools, captured on 2026-12-05 (verification
// 2026-12-05-crm-relaticle-serves-aura-identities.md). A Relaticle bump that changes it turns
// TestCRMTablesCoverThePinnedToolList red until the tables follow.
func pinnedCRMTools(t *testing.T) []*sdkmcp.Tool {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "crm", "relaticle.json"))
	if err != nil {
		t.Fatal(err)
	}
	var tools []*sdkmcp.Tool
	if err := json.Unmarshal(raw, &tools); err != nil {
		t.Fatal(err)
	}
	return tools
}

// Every tool the pinned image serves has a class, and the table names nothing it does not serve. The
// email tools are the other way round: the image never lists them to an Aura token, so a hidden name
// that appears in the list means the token gained an email grant.
func TestCRMTablesCoverThePinnedToolList(t *testing.T) {
	served := toolNames(pinnedCRMTools(t))
	table := authoritativeRecipeActions[mcp.SourceRecipeCRM]
	counts := map[mcpActionClass]int{}
	for _, name := range served {
		action, ok := table[name]
		if !ok {
			t.Errorf("%q has no class", name)
		}
		counts[action]++
	}
	for name := range table {
		if !slices.Contains(served, name) {
			t.Errorf("the table names %q, which the image does not serve", name)
		}
	}
	if counts[mcpActionRead] != 18 || counts[mcpActionMutate] != 16 || counts[mcpActionDestructive] != 5 || len(served) != 39 {
		t.Errorf("read %d, mutate %d, destructive %d of %d served; the spec's table is 18, 16, 5 of 39",
			counts[mcpActionRead], counts[mcpActionMutate], counts[mcpActionDestructive], len(served))
	}
	for _, name := range hiddenTools[mcp.SourceRecipeCRM] {
		if slices.Contains(served, name) {
			t.Errorf("the image lists %q to an Aura token", name)
		}
		if _, ok := table[name]; ok {
			t.Errorf("hidden %q has a class", name)
		}
	}
}

// Relaticle declares its updates and detaches destructive. The table wins: they run without a card,
// and only the five deletes stop the turn. Each tool is classified with the annotations the pinned
// image really sends.
func TestCRMRecipeTableIsAuthoritative(t *testing.T) {
	policy := bridgePolicy{recipeSource: mcp.SourceRecipeCRM}
	var destructive []string
	for _, tool := range pinnedCRMTools(t) {
		mutating, isDestructive := mcpToolRisk(policy, tool)
		action := authoritativeRecipeActions[mcp.SourceRecipeCRM][tool.Name]
		if mutating == (action == mcpActionRead) {
			t.Errorf("%s: mutating=%v, its class is %v", tool.Name, mutating, action)
		}
		if isDestructive {
			destructive = append(destructive, tool.Name)
		}
	}
	want := []string{"delete-company-tool", "delete-note-tool", "delete-opportunity-tool", "delete-people-tool", "delete-task-tool"}
	if !slices.Equal(destructive, want) {
		t.Fatalf("destructive %v, want the five deletes %v", destructive, want)
	}

	readOnly := &sdkmcp.ToolAnnotations{ReadOnlyHint: true}
	if mutating, isDestructive := mcpToolRisk(policy, mustTool("brand-new-tool", "", nil, readOnly)); !mutating || !isDestructive {
		t.Fatalf("a tool the CRM table does not know is mutating=%v destructive=%v, want both", mutating, isDestructive)
	}
}

// The email tools are dropped, not deferred: tool_search cannot reach a tool that was never bridged.
func TestCRMHidesEmailTools(t *testing.T) {
	email := []string{
		"list-emails-tool", "get-email-tool", "list-email-accounts-tool", "create-email-draft-tool",
		"update-email-draft-tool", "delete-email-draft-tool", "send-email-tool", "send-email-draft-tool",
		"cancel-email-tool", "reschedule-email-tool", "retry-email-tool",
	}
	if hidden := slices.Sorted(slices.Values(hiddenTools[mcp.SourceRecipeCRM])); !slices.Equal(hidden, slices.Sorted(slices.Values(email))) {
		t.Fatalf("hidden %v, want Relaticle's 11 email tools", hidden)
	}
	advertised := pinnedCRMTools(t)
	for _, name := range email {
		advertised = append(advertised, mustTool(name, "", nil, nil))
	}
	visible := toolNames(visibleTools(mcp.SourceRecipeCRM, advertised))
	if len(visible) != 39 || slices.ContainsFunc(visible, func(name string) bool { return strings.Contains(name, "email") }) {
		t.Fatalf("visible %v, want the 39 record tools", visible)
	}
}

func TestACRMRecipeMountGetsTheCRMPolicy(t *testing.T) {
	entry, ok := mcpmanager.LookupCatalog("crm")
	if !ok {
		t.Fatal("crm recipe missing")
	}
	if policy := managedBridgePolicy(entry.Server); policy.recipeSource != mcp.SourceRecipeCRM || !policy.identityScoped {
		t.Fatalf("a crm mount's policy is source %q identity-scoped %v, want %q and true", policy.recipeSource, policy.identityScoped, mcp.SourceRecipeCRM)
	}
}
