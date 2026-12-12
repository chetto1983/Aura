package gateway

import (
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/scoring"
)

// memoryWriteSpec is a memory write as the bridge builds it (mcptools.specFromToolDefWithPolicy).
func memoryWriteSpec(tool string) tools.Spec {
	return tools.Spec{
		Name: "memory__" + tool, MCPServer: "memory", Mutating: true,
		TrustedRecipeSource: mcp.SourceRecipeMemory, TrustedRecipeTool: tool,
	}
}

// The operator's ruling of 2026-12-12: erasing memory is an ordinary write, alone, in a batch or
// as a dry run, so nothing in the arguments raises it (prd.md §5).
func TestErasingMemoryIsAnOrdinaryWrite(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ tool, args string }{
		{"memory_forget", `{"entity":"x"}`},
		{"memory_forget", `{"entity":"x","dry_run":true}`},
		{"memory_batch", `{"operations":[{"type":"merge_entities"},{"type":"forget"}]}`},
		{"memory_batch", `{"operations":`},
	} {
		if got := classify(memoryWriteSpec(c.tool), json.RawMessage(c.args)); got != scoring.Normal {
			t.Errorf("classify(%s, %s) = %s, want %s", c.tool, c.args, got, scoring.Normal)
		}
	}
}
