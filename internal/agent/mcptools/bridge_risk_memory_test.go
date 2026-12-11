package mcptools

import (
	"encoding/json"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/mcp"
)

func memoryRecipePolicy() bridgePolicy {
	return managedBridgePolicy(mcp.ManagedServer{Source: mcp.SourceRecipeMemory, Trust: mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe}})
}

// forgetTool is memory_forget as cmd/arcadedb-mcp declares it.
func forgetTool(destructiveHint bool) *sdkmcp.Tool {
	return &sdkmcp.Tool{
		Name:        "memory_forget",
		InputSchema: map[string]any{"type": "object"},
		Annotations: &sdkmcp.ToolAnnotations{DestructiveHint: &destructiveHint, IdempotentHint: true},
	}
}

// The recipe table decides, so a server that declares the erasure harmless cannot lower it.
func TestTheBridgedMemoryForgetIsDestructiveWhateverTheServerDeclares(t *testing.T) {
	t.Parallel()
	for _, hint := range []bool{true, false} {
		spec := specFromToolDefWithPolicy("memory", forgetTool(hint), memoryRecipePolicy())
		if !spec.Mutating || !spec.Destructive {
			t.Errorf("memory_forget with DestructiveHint=%v bridged as mutating=%v destructive=%v, want both",
				hint, spec.Mutating, spec.Destructive)
		}
	}
}

func TestTheBridgedMemoryForgetDryRunIsRecognised(t *testing.T) {
	t.Parallel()
	dryRun := json.RawMessage(`{"entity":"x","dry_run":true}`)

	spec := specFromToolDefWithPolicy("memory", forgetTool(true), memoryRecipePolicy())
	if !MemoryForgetDryRun(spec, dryRun) {
		t.Errorf("the memory recipe's memory_forget dry run is not recognised: recipe %q/%q",
			spec.TrustedRecipeSource, spec.TrustedRecipeTool)
	}
	for _, raw := range []string{`{"entity":"x"}`, `{"entity":"x","dry_run":false}`} {
		if MemoryForgetDryRun(spec, json.RawMessage(raw)) {
			t.Errorf("%s is taken for a dry run", raw)
		}
	}

	unmanaged := specFromToolDefWithPolicy("memory", forgetTool(true), defaultBridgePolicy("memory"))
	if MemoryForgetDryRun(unmanaged, dryRun) {
		t.Error("an unmanaged server's memory_forget is trusted as the recipe's")
	}
	batch := specFromToolDefWithPolicy("memory", &sdkmcp.Tool{Name: "memory_batch", InputSchema: map[string]any{"type": "object"}}, memoryRecipePolicy())
	if MemoryForgetDryRun(batch, dryRun) {
		t.Error("memory_batch with dry_run is taken for a memory_forget dry run")
	}
}

// The operator's ruling of 2026-12-11: memory is not destructive, so merges and batches run
// without a card, in chat and in scheduled runs, whatever the server's hint. Only forgetting
// asks (prd.md §5, 2026-12-11).
func TestMemoryHygieneWritesAreMutateWhateverTheServerDeclares(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"memory_batch", "memory_merge_entities"} {
		tool := &sdkmcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"},
			Annotations: &sdkmcp.ToolAnnotations{DestructiveHint: new(true), IdempotentHint: true}}
		spec := specFromToolDefWithPolicy("memory", tool, memoryRecipePolicy())
		if !spec.Mutating || spec.Destructive {
			t.Errorf("%s bridged as mutating=%v destructive=%v, want a plain write", name, spec.Mutating, spec.Destructive)
		}
	}
}

// A tool the memory table does not name was tiered by nobody: it fails closed.
func TestAnUnlistedMemoryToolFailsClosed(t *testing.T) {
	t.Parallel()
	tool := &sdkmcp.Tool{Name: "memory_rewrite_everything", InputSchema: map[string]any{"type": "object"},
		Annotations: &sdkmcp.ToolAnnotations{ReadOnlyHint: true}}
	spec := specFromToolDefWithPolicy("memory", tool, memoryRecipePolicy())
	if !spec.Mutating || !spec.Destructive {
		t.Errorf("unlisted memory tool bridged as mutating=%v destructive=%v, want both", spec.Mutating, spec.Destructive)
	}
}

func TestMemoryBatchForgetsReadsTheOperations(t *testing.T) {
	t.Parallel()
	batch := specFromToolDefWithPolicy("memory", &sdkmcp.Tool{Name: "memory_batch", InputSchema: map[string]any{"type": "object"}}, memoryRecipePolicy())
	for raw, want := range map[string]bool{
		`{"operations":[{"type":"upsert_fact"},{"type":"merge_entities"}]}`: false,
		`{"operations":[{"type":"supersede_fact"},{"type":"forget"}]}`:      true,
		`{"operations":[]}`: false,
		// What the server would not decode cannot be graded: fail closed.
		`{"operations":[{"type":"forget"`:                    true,
		`{"operations":"forget"}`:                            true,
		`{"operations":[{"type":7}]}`:                        true,
		`{"operations":[],"operations":[{"type":"forget"}]}`: true,
		``: true,
	} {
		if got := MemoryBatchForgets(batch, json.RawMessage(raw)); got != want {
			t.Errorf("MemoryBatchForgets(%s) = %v, want %v", raw, got, want)
		}
	}
	unmanaged := specFromToolDefWithPolicy("memory", &sdkmcp.Tool{Name: "memory_batch", InputSchema: map[string]any{"type": "object"}}, defaultBridgePolicy("memory"))
	if MemoryBatchForgets(unmanaged, json.RawMessage(`{"operations":[{"type":"forget"}]}`)) {
		t.Error("an unmanaged server's memory_batch is graded as the recipe's")
	}
}
