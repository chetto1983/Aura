package tools

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/chetto1983/aura/internal/mcp"
)

// list reads the registry; it shows credential names, never a value.
func (t *MCPServerTool) list(ctx context.Context) (ToolResult, error) {
	if _, err := t.operator(ctx); err != nil {
		return ToolResult{}, err
	}
	servers := t.Backend.Servers().MCPServers
	if len(servers) == 0 {
		return NewResult(ctx, "No MCP servers are installed.\n")
	}
	removable := t.Backend.RemovableServers()
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		writeServerLine(&b, name, servers[name], t.Backend.Mounted(name), removable[name])
	}
	return NewResult(ctx, b.String())
}

func writeServerLine(b *strings.Builder, name string, s mcp.ManagedServer, mounted, removable bool) {
	runs := s.URL
	if runs == "" {
		runs = strings.Join(append([]string{s.Command}, s.Args...), " ")
	}
	_, trust, _ := mcp.Classify(s)
	fmt.Fprintf(b, "- %s: %s", name, runs)
	if mcp.IsBoxRuntime(s) {
		b.WriteString(" (in the box)")
	}
	fmt.Fprintf(b, "; enabled=%t, trust=%s, mounted=%t, removable=%t", s.Enabled == nil || *s.Enabled, trust, mounted, removable)
	if keys := credentialNames(s); len(keys) > 0 {
		fmt.Fprintf(b, "; credentials: %s", strings.Join(keys, ", "))
	}
	b.WriteString("\n")
}

// credentialNames names each stored Env key as the cockpit shows it: a remote server's as the
// header or token it sends.
func credentialNames(s mcp.ManagedServer) []string {
	var names []string
	for _, entry := range s.Env {
		key, _, _ := strings.Cut(entry, "=")
		if s.URL != "" {
			if header, ok := strings.CutPrefix(key, "MCP_HEADER_"); ok {
				key = "header " + header
			} else if key == mcp.BearerTokenEnvKey {
				key = "Bearer token"
			}
		}
		names = append(names, key)
	}
	return names
}
