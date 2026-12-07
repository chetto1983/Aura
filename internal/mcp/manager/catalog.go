package manager

import (
	"sort"

	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/sidecarurl"
)

// memoryRecipeURL is the ArcadeDB memory MCP endpoint.
func memoryRecipeURL() string { return sidecarurl.Memory() + "/mcp/" }

// whatsappRecipeURL is the WhatsApp bridge's MCP endpoint.
func whatsappRecipeURL() string { return sidecarurl.WhatsAppMCP() + "/mcp/" }

// calendarRecipeURL is the PIM sidecar's MCP-over-HTTP endpoint — the server root "/".
func calendarRecipeURL() string { return sidecarurl.PIM() + "/" }

// mailRecipeURL is the managed Gofer's MCP endpoint, spelled as Gofer lists it among its
// token audiences (GOFER_MCP_AUDIENCES in compose.yaml).
func mailRecipeURL() string { return sidecarurl.Gofer() + "/mcp" }

// crmRecipeURL is the team CRM's MCP endpoint, spelled as docker/aura-crm lists it among its token
// audiences (AURA_CRM_AUDIENCES in compose.yaml).
func crmRecipeURL() string { return sidecarurl.CRM() + "/mcp" }

// CRMServerName is the team CRM's server name, which the cockpit's CRM routes reach it by.
const CRMServerName = "crm"

// MailServerName is the managed Gofer's server name, which the cockpit's address book reaches it by.
const MailServerName = "mail"

// CatalogEntry describes a built-in managed MCP server recipe, pairing
// LLM-facing metadata (summary, trust class, runtime) with the concrete
// mcp.ManagedServer launch spec used to install it.
type CatalogEntry struct {
	Name        string            `json:"name"`
	Summary     string            `json:"summary"`
	Source      string            `json:"source"`
	TrustClass  string            `json:"trustClass"`
	Runtime     string            `json:"runtime"`
	RequiredEnv []string          `json:"requiredEnv,omitempty"`
	Server      mcp.ManagedServer `json:"server"`
}

// BuiltInCatalog returns the curated set of shipped MCP server recipes, sorted by name:
// the five sidecars (calendar, crm, mail, memory, whatsapp) and the box-run servers.
//
// The calculator recipe was retired. It was the only recipe whose runtime
// depended on a uv cache warmed at image build time, and that dependency could not
// be made to hold: the aura service mounts a named volume over /root/.cache/uv, and a
// named volume is seeded ONCE at creation and never refreshed, so the warmed cache was
// invisible to every image built after it.
// With UV_OFFLINE=1 there was no network to fall back to, the stdio server died
// during initialize, and the host reported it as "recv: unexpected EOF" — a transport
// fault it was not. What it bought (symbolic math, stats, matrices) the agent already
// reaches through shell_exec and python.
func BuiltInCatalog() []CatalogEntry {
	entries := []CatalogEntry{
		{
			// Aura PIM sidecar (forked calendar-mcp → chetto1983/aura-pim-mcp):
			// unified mail + calendar + contacts over MCP-over-HTTP. The agent mounts
			// the surface Deferred + calendar__*-namespaced through the existing
			// MountManagedServerWithOptions; Aura's trusted-recipe policy distinguishes reads,
			// reversible writes, and externally irreversible sends independently of
			// server-provided hints. The fork also drops bulk destructive tools.
			// Trusted recipe, install-on-demand (NOT default-on like memory):
			// per-deployment OAuth connect is driven by the cockpit via the sidecar's
			// token-gated admin REST API, so Aura boot never depends on this service.
			Name:       "calendar",
			Summary:    "Aura PIM sidecar (forked calendar-mcp): mail+calendar+contacts over streamable-HTTP",
			Source:     "recipe:calendar",
			TrustClass: mcp.TrustTrustedRecipe,
			Runtime:    "local",
			Server: mcp.ManagedServer{
				Type:   mcp.ServerTypeStreamableHTTP,
				URL:    calendarRecipeURL(),
				Source: "recipe:calendar",
				Trust:  mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
			},
		},
		{
			// The managed Gofer (chetto1983/gofer, branch aura): one Gofer user per Aura
			// identity, named by the identity's own token. Install-on-demand until it
			// replaces the calendar PIM, so an appliance never mounts two mail tool sets.
			Name:       MailServerName,
			Summary:    "Gofer mail, calendar and contacts, one Gofer user per Aura identity (streamable-HTTP)",
			Source:     "recipe:mail",
			TrustClass: mcp.TrustTrustedRecipe,
			Runtime:    "local",
			Server: mcp.ManagedServer{
				Type:   mcp.ServerTypeStreamableHTTP,
				URL:    mailRecipeURL(),
				Source: "recipe:mail",
				Trust:  mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
			},
		},
		{
			// The team CRM (Relaticle, docker/aura-crm): one workspace every identity shares, each signed
			// in by its own token, so a record names the person who wrote it. Default-on in the
			// appliance container (runtimeset.go).
			Name:       CRMServerName,
			Summary:    "Relaticle team CRM: companies, people, deals, tasks and notes, one workspace shared by every identity (streamable-HTTP)",
			Source:     mcp.SourceRecipeCRM,
			TrustClass: mcp.TrustTrustedRecipe,
			Runtime:    "local",
			Server: mcp.ManagedServer{
				Type:   mcp.ServerTypeStreamableHTTP,
				URL:    crmRecipeURL(),
				Source: mcp.SourceRecipeCRM,
				Trust:  mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
			},
		},
		{
			Name:       "whatsapp",
			Summary:    "chetto1983/whatsapp-mcp whatsmeow bridge sibling (FastMCP streamable-HTTP)",
			Source:     "recipe:whatsapp",
			TrustClass: mcp.TrustTrustedRecipe,
			Runtime:    "local",
			Server: mcp.ManagedServer{
				Type:   mcp.ServerTypeStreamableHTTP,
				URL:    whatsappRecipeURL(),
				Source: "recipe:whatsapp",
				Trust:  mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
			},
		},
		{
			// agent-browser's own MCP server, shipped in docker/aura-sandbox. It runs in
			// each identity's box, one process per identity, so a login made there stays in
			// that identity's box and its tools reach nobody else's (prd.md §12). The box
			// image's entry point supplies the per-identity state key.
			Name:       browserRecipeName,
			Summary:    "agent-browser in the sandbox box: a real Chromium per identity, logins kept in its box",
			Source:     BrowserRecipeSource,
			TrustClass: mcp.TrustTrustedRecipe,
			Runtime:    mcp.RuntimeKindBox,
			Server: mcp.ManagedServer{
				Command: "agent-browser",
				Args:    []string{"mcp"},
				Source:  BrowserRecipeSource,
				Trust:   mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
				Runtime: mcp.ManagedRuntime{Kind: mcp.RuntimeKindBox},
			},
		},
		{
			// Aura's own ArcadeDB MCP (cmd/arcadedb-mcp). Mounts the memory__* surface
			// Deferred + namespaced through the existing MountManagedServerWithOptions
			// (D-06/D-07). Trusted (NOT remote_http) so it can mount default-on
			// (D-08); the URL has no launch Command (HTTP recipe).
			//
			// Facts are bitemporal: a fact is never overwritten, its validity window
			// is closed, so both what is true now and what was true then stay
			// answerable.
			Name:       "memory",
			Summary:    "Aura ArcadeDB memory (bitemporal facts + entities, full-text and graph retrieval)",
			Source:     mcp.SourceRecipeMemory,
			TrustClass: mcp.TrustTrustedRecipe,
			Runtime:    "local",
			Server: mcp.ManagedServer{
				Type:   mcp.ServerTypeStreamableHTTP,
				URL:    memoryRecipeURL(),
				Source: mcp.SourceRecipeMemory,
				Trust:  mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
			},
		},
	}
	entries = append(entries, craftCatalogEntries()...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries
}

// LookupCatalog returns the built-in catalog entry with the given name,
// reporting whether a match was found.
func LookupCatalog(name string) (CatalogEntry, bool) {
	for _, entry := range BuiltInCatalog() {
		if entry.Name == name {
			return entry, true
		}
	}
	return CatalogEntry{}, false
}
