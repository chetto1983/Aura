package agui

import (
	"cmp"
	"net/http"
	"slices"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/gateway"
)

// connectorTool is one tool of a connector and what Aura does with it for the signed-in person.
// Tool is the registered name, which rules and grants are kept by and the page sends back as it is.
type connectorTool struct {
	Tool   string           `json:"tool"`
	Name   string           `json:"name"`
	Title  string           `json:"title"`
	Answer gateway.Standing `json:"answer"`
}

// handleMCPTools serves GET /api/governance/mcp/{name}/tools: the connector's registered tools,
// each with the gateway's answer to the signed-in person. It opens no session and starts no box: a
// sleeping server's tools stay registered, and one with none yet has an empty list.
func (s *Server) handleMCPTools(w http.ResponseWriter, r *http.Request) {
	if s.governance.MCP == nil || s.policyTools == nil || s.toolStanding == nil {
		http.Error(w, "connector tools not available", http.StatusServiceUnavailable)
		return
	}
	name := r.PathValue("name")
	if _, ok := s.governance.MCP.Servers().MCPServers[name]; !ok {
		http.Error(w, "mcp server not found", http.StatusNotFound)
		return
	}
	ctx := scopedCtx(r.Context())
	items := []connectorTool{}
	for _, tool := range s.policyTools.All() {
		spec := tool.Spec()
		if spec.MCPServer != name {
			continue
		}
		items = append(items, connectorTool{
			Tool: spec.Name,
			// The server's own name for it: the registered one may be cut short and hashed.
			Name:   SanitizeString(cmp.Or(spec.TrustedRecipeTool, spec.Name)),
			Title:  SanitizeString(spec.Title),
			Answer: s.toolStanding.Standing(ctx, spec),
		})
	}
	slices.SortFunc(items, func(a, b connectorTool) int {
		return cmp.Or(cmp.Compare(a.Title, b.Title), cmp.Compare(a.Name, b.Name))
	})
	writeJSON(w, map[string]any{"tools": items})
}

// connectorToolSpec is the mounted connector's tool registered under name. Aura's own tools are of
// no connector.
func (s *Server) connectorToolSpec(name string) (tools.Spec, bool) {
	for _, tool := range s.policyTools.All() {
		if spec := tool.Spec(); spec.Name == name && spec.MCPServer != "" {
			return spec, true
		}
	}
	return tools.Spec{}, false
}
