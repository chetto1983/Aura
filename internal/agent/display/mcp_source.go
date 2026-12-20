package display

import "strings"

// TrustedMCP is a bridge-owned recipe identity attached to a completed MCP call.
// Only the host result metadata or an owner-scoped invocation fact may supply it.
type TrustedMCP struct {
	Recipe string
	Tool   string
}

// TrustedMCPFromMeta accepts the exact metadata shape the managed bridge emits. Matching the
// model-facing name stops a marker for one call from being reused on another during snapshot
// reconstruction. A marker of the retired calendar recipe, which conversations keep in their
// history, is no recipe's: its call replays as a raw card.
func TrustedMCPFromMeta(meta map[string]any, toolName string) *TrustedMCP {
	raw, ok := meta["aura_display_source"].(map[string]any)
	if !ok || len(raw) != 2 {
		return nil
	}
	recipe, recipeOK := raw["recipe"].(string)
	tool, toolOK := raw["tool"].(string)
	if !recipeOK || !toolOK || tool == "" || (recipe != "recipe:memory" && recipe != "recipe:whatsapp") {
		return nil
	}
	separator := strings.LastIndex(toolName, "__")
	if separator <= 0 || toolName[separator+2:] != tool {
		return nil
	}
	return &TrustedMCP{Recipe: recipe, Tool: tool}
}
