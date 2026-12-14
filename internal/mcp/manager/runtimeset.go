package manager

import (
	"maps"
	"os"
	"strings"

	"github.com/chetto1983/aura/internal/mcp"
)

// runtimeset.go answers "what does this host mount?" — the registry's servers plus the
// catalog recipes that are on by default.

// Default-on catalog keys. Memory is a core capability EVERYWHERE; the rest are
// default-on only inside the Aura appliance image, where each one's backing sidecar
// is a declared compose service of the same stack.
const (
	memoryRecipeName   = "memory"
	calendarRecipeName = "calendar"
	whatsappRecipeName = "whatsapp"
	browserRecipeName  = "browser"
)

// BrowserRecipeSource marks the agent-browser recipe, whose tools the bridge grades by
// its own table rather than by the server's hints.
const BrowserRecipeSource = mcp.BrowserRecipeSource

// containerDefaultOnRecipes mount out of the box inside the appliance image.
//
// calculator used to be here, on the premise that the image warm-caches its uvx package
// so the stdio server starts without egress. The premise was false: the aura service
// mounts a named volume over /root/.cache/uv, a named volume is seeded once and never
// refreshed, so the warmed cache was invisible to every later image. See
// manager.BuiltInCatalog for the full account of why the recipe is gone.
//
// calendar + whatsapp: their sidecars (aura-pim-mcp, aura-whatsapp) ship in the same
// compose file as the agent, so on the appliance they are always present. They were
// install-on-demand, and that made a trap the operator could not see: the cockpit's
// Connect panel pairs the device — scan the QR, WhatsApp says linked — but pairing a
// device is not the same as mounting its tools, and nothing in that flow ran
// `aura mcp install`. The result was a WhatsApp that showed as connected while the agent
// had zero WhatsApp tools, with no error anywhere to explain the gap. Same for Calendar.
// Being on the list does not force them: an explicit `aura mcp disable whatsapp` still
// wins, and a missing sidecar fail-softs to a WARN drop at mount like any other server.
//
// browser and the Craft servers: the appliance runs every identity's sandbox box from the same
// image, which ships agent-browser and the six Craft CLIs, so their MCP servers are always there to
// start.
//
// crm: the updater brings aura-crm up on every appliance, and the same trap followed. On the lab
// VM on 2026-12-07 the sidecar was healthy while the agent mounted no crm tools and the cockpit's
// CRM read "not installed" (prd.md §13, 2026-12-07).
//
// mail: Gofer is the agent's mail, and its sidecar aura-gofer always runs in the same compose
// file. It mounts next to the PIM's calendar until the PIM retires.
var containerDefaultOnRecipes = append([]string{calendarRecipeName, whatsappRecipeName, browserRecipeName, CRMServerName, MailServerName},
	mcp.CraftServers...)

// RuntimeSet composes what this host will actually mount from `managed`: the runnable
// server configs plus the policy map (the managed recipes an operator may enable/disable).
//
// It takes the document rather than fetching one because there is exactly one place that
// knows where servers live — the registry — and this package is not it. It used to read the
// managed JSON file itself, from inside internal/config, which is how the board and the
// write path ended up answering from two different copies of the same registry.
//
// There was also a second declaration source here: AURA_MCP_SERVERS_JSON, an env override
// that could add servers and shadow managed ones. It is gone. A second way to declare the
// same thing is a second thing to keep in sync, and it bought nothing `aura mcp add` does
// not — while its rows arrived with a source no write path could edit, so a server declared
// that way appeared on the board and refused every mutation.
func RuntimeSet(managed mcp.ManagedConfig) (map[string]mcp.ServerConfig, map[string]mcp.ManagedServer, error) {
	managedServers, err := RuntimeServers(managed)
	if err != nil {
		return nil, nil, err
	}
	runnableManaged, err := RunnableManagedServers(managed)
	if err != nil {
		return nil, nil, err
	}
	policies := make(map[string]mcp.ManagedServer, len(runnableManaged))
	maps.Copy(policies, runnableManaged)
	out := make(map[string]mcp.ServerConfig, len(managedServers))
	maps.Copy(out, managedServers)
	// Default-on (D-08): memory is a core capability, so it mounts out of the box with no
	// `aura mcp install`; an explicit `aura mcp disable memory` still wins (D-09).
	injectDefaultOnMemory(policies, managed)
	injectDefaultOnContainerRecipes(policies, managed)
	if len(out) == 0 && len(policies) == 0 {
		return nil, nil, nil
	}
	return out, policies, nil
}

// injectDefaultOn adds a catalog recipe to policies unless the operator has ANY say of
// their own (D-08 default-on, D-09 respect disable), so a fresh machine mounts it with no
// `aura mcp install`.
//
// Precedence (highest first):
//  1. ANY explicit entry in the managed doc wins — enabled (already in policies),
//     disabled (`aura mcp disable <name>`), trust-blocked, or excluded by the active
//     profile. The check is against the UNFILTERED managed.MCPServers, not the
//     profile-filtered policies map: a customized URL excluded by the active profile must
//     NOT be silently replaced by the catalog recipe, and a profile that excludes the
//     server keeps it unmounted (CR-01).
//  2. Otherwise (no operator entry at all) inject the catalog recipe.
func injectDefaultOn(policies map[string]mcp.ManagedServer, managed mcp.ManagedConfig, name string) {
	if _, ok := policies[name]; ok {
		return
	}
	if _, ok := managed.MCPServers[name]; ok {
		// Explicit operator entry (disabled, blocked, or profile-excluded — the
		// enabled+active case already returned via policies above).
		return
	}
	recipe, ok := LookupCatalog(name)
	if !ok {
		return
	}
	source := strings.TrimSpace(recipe.Server.Source)
	for _, server := range managed.MCPServers {
		if source != "" && strings.TrimSpace(server.Source) == source {
			return
		}
	}
	policies[name] = recipe.Server
}

// injectDefaultOnMemory keeps memory on out of the box on EVERY host, container or not:
// it is a core capability, not an appliance convenience.
func injectDefaultOnMemory(policies map[string]mcp.ManagedServer, managed mcp.ManagedConfig) {
	injectDefaultOn(policies, managed, memoryRecipeName)
}

// injectDefaultOnContainerRecipes turns on the recipes whose backing sidecar ships in the
// appliance image/compose stack. Outside the container it is a no-op — a dev host may have
// neither uvx nor the sidecars.
func injectDefaultOnContainerRecipes(policies map[string]mcp.ManagedServer, managed mcp.ManagedConfig) {
	if os.Getenv("AURA_IN_CONTAINER") != "1" {
		return
	}
	for _, name := range containerDefaultOnRecipes {
		injectDefaultOn(policies, managed, name)
	}
}
