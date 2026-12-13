package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/mcp"
)

type fakeMCPServerWriter struct {
	req     agui.MCPInstallRequest
	actor   string
	err     error
	removed string
}

func (f *fakeMCPServerWriter) InstallServer(_ context.Context, actor string, req agui.MCPInstallRequest) (agui.MCPWriteResult, error) {
	f.actor, f.req = actor, req
	if f.err != nil {
		return agui.MCPWriteResult{}, f.err
	}
	return agui.MCPWriteResult{Name: req.Name, Probe: &mcp.ProbeResult{OK: true, ToolCount: 2}}, nil
}

func (f *fakeMCPServerWriter) RemoveServer(_ context.Context, _ string, name string) error {
	f.removed = name
	return f.err
}

func TestMCPServerToolBackendInstallMapsRequest(t *testing.T) {
	writer := &fakeMCPServerWriter{}
	backend := mcpServerToolBackend{write: writer}
	probe, err := backend.Install(context.Background(), "op", tools.MCPServerInstall{
		Name: "time", Command: "uvx", Args: []string{"mcp-server-time"}, Env: []string{"TZ="}, Box: true,
	})
	if err != nil || probe == nil || probe.ToolCount != 2 {
		t.Fatalf("Install = %#v, %v", probe, err)
	}
	if writer.actor != "op" || writer.req.Name != "time" || writer.req.Command != "uvx" || writer.req.Runtime != mcp.RuntimeKindBox ||
		!slices.Equal(writer.req.Args, []string{"mcp-server-time"}) || !slices.Equal(writer.req.Env, []string{"TZ="}) || writer.req.URL != "" {
		t.Fatalf("request = %#v by %q", writer.req, writer.actor)
	}

	if _, err := backend.Install(context.Background(), "op", tools.MCPServerInstall{Name: "maps", URL: "https://a.test/mcp"}); err != nil {
		t.Fatalf("remote Install: %v", err)
	}
	if writer.req.Runtime != "" || writer.req.URL != "https://a.test/mcp" {
		t.Fatalf("remote request = %#v", writer.req)
	}

	writer.err = agui.ErrMCPServerExists
	if _, err := backend.Install(context.Background(), "op", tools.MCPServerInstall{Name: "maps", URL: "https://a.test/mcp"}); !errors.Is(err, tools.ErrMCPServerExists) {
		t.Fatalf("existing: %v, want tools.ErrMCPServerExists", err)
	}
}
