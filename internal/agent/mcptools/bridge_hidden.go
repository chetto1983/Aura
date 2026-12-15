package mcptools

import (
	"slices"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// hiddenTools are the tools a recipe's server offers that must never reach the agent. They are dropped, not
// deferred: deferral keeps a tool reachable through tool_search (bridge_hidden_test.go records why that
// matters for memory), and these must not be reachable.
//
// A Craft server's are the tools that photograph or drive its desktop window. The box has no window, so each
// fails ("no UI in headless mode": spikes/craft-mcp/FINDINGS.md, verdict 10), and none of the servers has a
// flag to leave them out. The agent's eyes are the headless renders each server keeps (render_page,
// render_slide, render_preview, render_frame; a sheet through GridCraft's file.exportPdf).
//
// The CRM's are Relaticle's email tools (crmEmailTools).
//
// The browser's are agent-browser's experimental flows (0.45): flow_run replays a saved task by sending its
// recorded requests straight to the site with the session's cookies, past the per-call URL and argument
// checks of bridge_browser_arguments.go.
var hiddenTools = map[string][]string{
	mcp.CraftRecipeSource("gridcraft"): {"screenshot"},
	mcp.CraftRecipeSource("wordcraft"): {"screenshot", "click", "key", "ui_inspect"},
	mcp.CraftRecipeSource("deckcraft"): {"screenshot", "call_app"},
	mcp.CraftRecipeSource("filmcraft"): {
		"ui_click", "ui_control", "ui_drag", "ui_elements", "ui_inspect", "ui_key", "ui_screenshot", "ui_type",
	},
	mcp.CraftRecipeSource("photocraft"): {
		"control_call", "ui_inspect", "ui_menu_invoke", "ui_pointer", "ui_screenshot", "ui_set",
	},
	mcp.SourceRecipeCRM: crmEmailTools,
	mcpmanager.BrowserRecipeSource: {
		"agent_browser_flow_list", "agent_browser_flow_run", "agent_browser_flow_save", "agent_browser_flow_steps",
	},
}

// visibleTools is advertised without source's hidden tools.
func visibleTools(source string, advertised []*sdkmcp.Tool) []*sdkmcp.Tool {
	hidden := hiddenTools[source]
	if len(hidden) == 0 {
		return advertised
	}
	return slices.DeleteFunc(slices.Clone(advertised), func(t *sdkmcp.Tool) bool { return slices.Contains(hidden, t.Name) })
}
