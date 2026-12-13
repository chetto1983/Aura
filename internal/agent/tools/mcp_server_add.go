package tools

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/chetto1983/aura/internal/mcp"
)

const errValueNotName = "names only; the operator types the values in the cockpit"

// add installs a server without a card (operator, 2026-12-13): a server's credentials are
// named, stored empty, and filled by the operator in the cockpit.
func (t *MCPServerTool) add(ctx context.Context, a mcpServerArgs) (ToolResult, error) {
	if err := operatorPresent(ctx, "add "+a.Name); err != nil {
		return ToolResult{}, err
	}
	actor, err := t.operator(ctx)
	if err != nil {
		return ToolResult{}, err
	}
	if a.Name == "" {
		return ToolResult{}, errors.New("mcp_server add: give the server a name")
	}
	req, shown, err := installRequest(a)
	if err != nil {
		return ToolResult{}, err
	}
	probe, err := t.Backend.Install(ctx, actor, req)
	if errors.Is(err, ErrMCPServerExists) {
		return ToolResult{}, fmt.Errorf("mcp_server add: server %q is already installed; mcp_server action=list shows it", a.Name)
	}
	if err != nil {
		return ToolResult{}, fmt.Errorf("mcp_server add %s: %w", a.Name, err)
	}
	return NewResult(ctx, emptyRowsReply(a.Name, probe, shown))
}

// installRequest builds the install and the credential names its reply shows.
func installRequest(a mcpServerArgs) (MCPServerInstall, []string, error) {
	hasURL, hasPackage := strings.TrimSpace(a.URL) != "", strings.TrimSpace(a.Package) != ""
	switch {
	case hasURL && hasPackage:
		return MCPServerInstall{}, nil, errors.New("mcp_server add: give url (a remote server) or package (an npx/uvx server), not both")
	case hasURL:
		return remoteInstall(a)
	case hasPackage:
		return MCPServerInstall{}, nil, errors.New("mcp_server add: a package server is not available yet")
	default:
		return MCPServerInstall{}, nil, errors.New("mcp_server add: give url (a remote server) or package (an npx/uvx server)")
	}
}

func remoteInstall(a mcpServerArgs) (MCPServerInstall, []string, error) {
	raw := strings.TrimSpace(a.URL)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		// A credential the operator fills later would otherwise cross the network in clear.
		return MCPServerInstall{}, nil, fmt.Errorf("mcp_server add: url %q must be an https URL", raw)
	}
	req := MCPServerInstall{Name: a.Name, URL: raw}
	var shown []string
	seen := map[string]bool{}
	for _, header := range a.Headers {
		header = strings.TrimSpace(header)
		if strings.Contains(header, "=") {
			return MCPServerInstall{}, nil, errors.New("mcp_server add: headers takes header " + errValueNotName)
		}
		key, err := mcp.HeaderEnvKey(header)
		if err != nil {
			return MCPServerInstall{}, nil, fmt.Errorf("mcp_server add: %w", err)
		}
		if seen[strings.ToLower(header)] {
			return MCPServerInstall{}, nil, fmt.Errorf("mcp_server add: header %s is given twice", header)
		}
		seen[strings.ToLower(header)] = true
		req.Env = append(req.Env, key+"=")
		shown = append(shown, "header "+header)
	}
	if a.Bearer {
		req.Env = append(req.Env, mcp.BearerTokenEnvKey+"=")
		shown = append(shown, "Bearer token")
	}
	return req, shown, nil
}

// emptyRowsReply tells the model what was installed and what the operator still has to fill.
func emptyRowsReply(name string, probe *mcp.ProbeResult, empty []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Installed MCP server %q.", name)
	switch {
	case probe == nil:
	case probe.OK:
		fmt.Fprintf(&b, " It answered with %d tools.", probe.ToolCount)
	default:
		fmt.Fprintf(&b, " Its first check failed: %s.", strings.TrimSpace(probe.Err))
	}
	if len(empty) > 0 {
		fmt.Fprintf(&b, "\nStored EMPTY, for the operator to fill: %s. Its tools fail until they are filled. "+
			"Tell the operator to type them in the cockpit: Governance → Server MCP → %q → \"Modifica ambiente\". Never ask for the values in chat.",
			strings.Join(empty, ", "), name)
	}
	return b.String() + "\n"
}
