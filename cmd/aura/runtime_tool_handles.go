package main

import (
	"context"
	"time"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/browsercontrol"
	"github.com/chetto1983/aura/internal/mcp"
)

type runtimeToolHandles struct {
	// MCPMounted remembers the servers mounted at boot and after it, for the name each declared.
	MCPMounted       *mountedMCPServers
	BackgroundShells *tools.BackgroundShells
	// BackgroundCalls holds the tool calls interactive turns moved to the background
	// (prd.md §15). Serve boot hooks it to the completion dispatcher and stops it on drain.
	BackgroundCalls *tools.BackgroundCalls
	// SkillManage is retained so chat boot can attach the live identity capability
	// checker to the exact process-global catalog writer registered for agent turns.
	SkillManage *tools.SkillManageTool
	// Pack is plugin_pack, retained so serve boot can bind its plugin backend once the live
	// mount exists.
	Pack *tools.PackTool
	// MCPServer is mcp_server, retained so serve boot can bind it to the cockpit's MCP write
	// provider once the live mount exists.
	MCPServer *tools.MCPServerTool
	// MailFollow is mail_follow, retained so serve boot can bind it to the database and the mail mount.
	MailFollow *tools.MailFollowTool
	// SwarmControl is swarm_control, retained so serve boot can bind it to the cockpit's server.
	SwarmControl  *tools.SwarmControl
	Memory        *mcptools.MountedServer
	MemoryContext *mountedMemoryContext
	// ShellPoll / ShellKill are retained so serve boot can wire their .Caps to the live
	// capability store (VERIF-7 / D-18): the pool-free manifest paths construct them with a
	// nil Caps (owner-only fail-closed), and serve.go sets Caps = the identity store once it
	// exists, making the admin cross-session poll/kill recovery exemption reachable.
	ShellPoll *tools.ShellPoll
	ShellKill *tools.ShellKill
	// ShellExec is retained so chat boot can wire its .Standing to the gateway.
	ShellExec *tools.ShellExec
	// SendFile is retained so serve boot can wire its .Assets to the live *assets.Service
	// (VERIF-7 / WEBART-01): the pool-free manifest / CLI paths construct it with a nil Assets
	// (path-only degrade, D-02), and serve.go sets Assets = the asset service once buildAssetService
	// has run, so an authenticated channel-driven delivery becomes an owned Garage asset.
	SendFile *tools.SendFile
	// MCPViews is the process-wide MCP Apps document catalog the mounts fill, and
	// ViewCallers maps ONLY the servers that actually catalogued a document to their
	// mounted supervisor — so a view's callback can never name a server that never
	// served it one. Both are nil on the registry paths that skip buildRegistryWithMCP,
	// which mount no MCP server and render nothing; every *ViewCatalog method tolerates
	// that.
	MCPViews    *mcp.ViewCatalog
	ViewCallers *mcptools.ViewCallers
	// MCPFiles materializes the files an MCP tool result carries into the calling
	// turn's box. Nil on the registry paths that skip buildRegistryWithMCP, which mount
	// no MCP server. `aura tools` does go through it, so it carries a router-less sink
	// it never reaches: it executes no tool.
	MCPFiles mcptools.FileSink
	// Elicitation is the fallback for requests no run can answer. Runtime mounts
	// advertise form elicitation; operator-less paths leave this nil.
	Elicitation mcptools.ElicitationConsent
	// MCPBox starts box-runtime MCP servers in the calling identity's sandbox. Nil where
	// there is no sandbox router, which refuses such a server instead of running it here.
	MCPBox     mcp.BoxLauncher
	BrowserBox mcptools.BrowserBox
	// Browser is the live view's control registry: the cockpit writes it, the browser
	// recipe's calls read it (prd.md §12). Nil on the paths with no live view, which then
	// refuse nothing.
	Browser *browsercontrol.Registry
	// Admins answers whether a CRM caller is an Aura administrator, on each call. Nil where
	// there is no database, which seats everyone as a Member.
	Admins mcptools.Administrators
	// Zone is the zone an identity reads the clock in (profileLocale.Location).
	Zone func(ctx context.Context, identityID string) *time.Location
	mediaToolHandles
}
