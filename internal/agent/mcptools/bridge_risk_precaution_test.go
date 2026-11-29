package mcptools

import (
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A precaution-tier tool is the one Destructive only because it is neither idempotent nor
// closed-world, while its server says it destroys nothing.
func TestPrecautionaryRisk(t *testing.T) {
	t.Parallel()
	no := func() *bool { return new(bool) }
	yes := true
	tests := []struct {
		name   string
		source string
		a      *sdkmcp.ToolAnnotations
		want   bool
	}{
		{name: "declared not destructive, open world by default", a: &sdkmcp.ToolAnnotations{DestructiveHint: no()}, want: true},
		{name: "declared open world", a: &sdkmcp.ToolAnnotations{DestructiveHint: no(), OpenWorldHint: &yes}, want: true},
		{name: "no annotations"},
		{name: "no destructive hint", a: &sdkmcp.ToolAnnotations{}},
		{name: "declared destructive", a: &sdkmcp.ToolAnnotations{DestructiveHint: &yes}},
		{name: "idempotent", a: &sdkmcp.ToolAnnotations{DestructiveHint: no(), IdempotentHint: true}},
		{name: "closed world", a: &sdkmcp.ToolAnnotations{DestructiveHint: no(), OpenWorldHint: no()}},
		{name: "read only", a: &sdkmcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: no()}},
		{name: "trusted recipe", source: calendarRecipeSource, a: &sdkmcp.ToolAnnotations{DestructiveHint: no()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := precautionaryRisk(bridgePolicy{recipeSource: tt.source}, &sdkmcp.Tool{Name: "x", Annotations: tt.a})
			if got != tt.want {
				t.Fatalf("precautionaryRisk = %v, want %v", got, tt.want)
			}
		})
	}
}

// The spec carries it from the mount, and a reconnect that changes the annotations moves it.
func TestBridgedSpecFollowsThePrecaution(t *testing.T) {
	t.Parallel()
	tool := &sdkmcp.Tool{Name: "run_hooks", Annotations: &sdkmcp.ToolAnnotations{DestructiveHint: new(bool)}}
	spec := specFromToolDefWithPolicy("broker", tool, bridgePolicy{})
	if !spec.Destructive || !spec.Precautionary {
		t.Fatalf("mounted spec destructive=%v precautionary=%v, want both", spec.Destructive, spec.Precautionary)
	}

	bt := &bridgedTool{name: tool.Name}
	bt.storeSpec(spec)
	yes := true
	bt.refreshSpec(&sdkmcp.Tool{Name: tool.Name, Annotations: &sdkmcp.ToolAnnotations{DestructiveHint: &yes}})
	if got := bt.Spec(); !got.Destructive || got.Precautionary {
		t.Fatalf("refreshed spec destructive=%v precautionary=%v, want destructive only", got.Destructive, got.Precautionary)
	}
}
