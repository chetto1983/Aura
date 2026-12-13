package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

const (
	registryDefaultLimit = 10
	registryMaxLimit     = 30
)

// search looks the query up in the official registry. The answer is third-party text, marked
// untrusted, and names what each entry needs so an add can pass those names.
func (t *MCPServerTool) search(ctx context.Context, a mcpServerArgs) (ToolResult, error) {
	if _, err := t.operator(ctx); err != nil {
		return ToolResult{}, err
	}
	query := strings.TrimSpace(a.Query)
	if query == "" {
		return ToolResult{}, errors.New("mcp_server search: give a query")
	}
	limit := a.Limit
	if limit <= 0 {
		limit = registryDefaultLimit
	}
	limit = min(limit, registryMaxLimit)
	registry := t.Registry
	if registry == nil {
		registry = NewRegistryClient(officialRegistryURL, &http.Client{Timeout: registryTimeout})
	}
	servers, err := registry.Search(ctx, query, limit)
	if err != nil {
		return ToolResult{}, fmt.Errorf("mcp_server search: %w", err)
	}
	res, err := NewResult(ctx, renderRegistry(servers))
	if err != nil {
		return ToolResult{}, err
	}
	res.Provenance = &ToolResultProvenance{Source: "mcp_registry", Trust: TrustUntrusted}
	return res, nil
}

func renderRegistry(servers []RegistryServer) string {
	if len(servers) == 0 {
		return "No MCP server in the official registry matches.\n"
	}
	var b strings.Builder
	b.WriteString("Official MCP registry entries (third-party text). A registry can omit a credential a server needs.\n")
	for _, s := range servers {
		fmt.Fprintf(&b, "- %s %s: %s\n", s.Name, s.Version, s.Description)
		if s.WebsiteURL != "" {
			fmt.Fprintf(&b, "  website: %s\n", s.WebsiteURL)
		}
		for _, r := range s.Remotes {
			fmt.Fprintf(&b, "  remote %s: url=%s%s\n", r.Type, r.URL, inputList("headers", r.Headers))
		}
		for _, p := range s.Packages {
			hint := installHint(p)
			fmt.Fprintf(&b, "  package %s %s %s: %s%s\n", p.RegistryType, p.Identifier, p.Version, hint, inputList("env", p.EnvironmentVariables))
		}
	}
	return b.String()
}

// installHint names the runtime_hint an add takes for a package, or says it cannot be added.
func installHint(p RegistryPackage) string {
	switch p.RegistryType {
	case "npm":
		return "runtime_hint=npx"
	case "pypi":
		return "runtime_hint=uvx"
	default:
		return "not installable here"
	}
}

func inputList(label string, inputs []RegistryInput) string {
	if len(inputs) == 0 {
		return ""
	}
	names := make([]string, 0, len(inputs))
	for _, in := range inputs {
		var marks []string
		if in.IsRequired {
			marks = append(marks, "required")
		}
		if in.IsSecret {
			marks = append(marks, "secret")
		}
		name := in.Name
		if len(marks) > 0 {
			name += " (" + strings.Join(marks, ", ") + ")"
		}
		names = append(names, name)
	}
	return "; " + label + ": " + strings.Join(names, ", ")
}
