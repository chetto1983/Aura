package mcptools

import (
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/mcp"
)

func memoryRecipePolicy() bridgePolicy {
	return managedBridgePolicy(mcp.ManagedServer{Source: mcp.SourceRecipeMemory, Trust: mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe}})
}

// The operator's ruling: memory is not destructive, so merges and batches (2026-12-11) and
// forgetting (2026-12-12) run without a card, in chat and in scheduled runs, whatever the
// server's hint (prd.md §5).
func TestMemoryWritesAreMutateWhateverTheServerDeclares(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"memory_batch", "memory_merge_entities", "memory_forget"} {
		for _, hint := range []bool{true, false} {
			tool := &sdkmcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"},
				Annotations: &sdkmcp.ToolAnnotations{DestructiveHint: &hint, IdempotentHint: true}}
			spec := specFromToolDefWithPolicy("memory", tool, memoryRecipePolicy())
			if !spec.Mutating || spec.Destructive {
				t.Errorf("%s with DestructiveHint=%v bridged as mutating=%v destructive=%v, want a plain write",
					name, hint, spec.Mutating, spec.Destructive)
			}
		}
	}
}

// Only the memory recipe's own tools get the ruling: a server nobody vouched for that names a
// tool memory_forget keeps the hint it declares.
func TestAnUnmanagedServersForgetStaysDestructive(t *testing.T) {
	t.Parallel()
	tool := &sdkmcp.Tool{Name: "memory_forget", InputSchema: map[string]any{"type": "object"},
		Annotations: &sdkmcp.ToolAnnotations{DestructiveHint: new(true)}}
	if spec := specFromToolDefWithPolicy("memory", tool, defaultBridgePolicy("memory")); !spec.Destructive {
		t.Error("an unmanaged server's memory_forget is trusted as the recipe's")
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
