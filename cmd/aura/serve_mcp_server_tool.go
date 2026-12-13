package main

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/mcp"
)

// mcpServerWriter is the part of the cockpit's MCP write provider the mcp_server tool uses.
type mcpServerWriter interface {
	InstallServer(ctx context.Context, actorIdentityID string, req agui.MCPInstallRequest) (agui.MCPWriteResult, error)
	RemoveServer(ctx context.Context, actorIdentityID, name string) error
}

// mcpServerToolBackend gives the mcp_server tool the cockpit's own install and remove, its MCP
// board, and the operator check (identity.create) the cockpit's governance routes require.
type mcpServerToolBackend struct {
	write  mcpServerWriter
	board  agui.MCPBoardProvider
	admins func(ctx context.Context, id string) (bool, error)
}

func (b mcpServerToolBackend) MayAdminister(ctx context.Context, id string) (bool, error) {
	return b.admins(ctx, id)
}

func (b mcpServerToolBackend) Servers() mcp.ManagedConfig        { return b.board.Servers() }
func (b mcpServerToolBackend) RemovableServers() map[string]bool { return b.board.RemovableServers() }
func (b mcpServerToolBackend) Mounted(name string) bool          { return b.board.Mounted(name) }

func (b mcpServerToolBackend) Install(ctx context.Context, actor string, req tools.MCPServerInstall) (*mcp.ProbeResult, error) {
	install := agui.MCPInstallRequest{Name: req.Name, URL: req.URL, Command: req.Command, Args: req.Args, Env: req.Env}
	if req.Box {
		install.Runtime = mcp.RuntimeKindBox
	}
	result, err := b.write.InstallServer(ctx, actor, install)
	if errors.Is(err, agui.ErrMCPServerExists) {
		return nil, tools.ErrMCPServerExists
	}
	if err != nil {
		return nil, err
	}
	return result.Probe, nil
}

func (b mcpServerToolBackend) Remove(ctx context.Context, actor, name string) error {
	return b.write.RemoveServer(ctx, actor, name)
}

// bindMCPServerTool binds the tool to the cockpit's providers; without a write provider (no
// database) it stays unbound and answers "not available".
func bindMCPServerTool(tool *tools.MCPServerTool, write agui.MCPWriteProvider, live *liveMCPMount, pool *pgxpool.Pool) {
	if tool == nil || write == nil || pool == nil {
		return
	}
	capabilities := identity.New(pool)
	tool.Backend = mcpServerToolBackend{
		write: write,
		board: mcpBoardAdapter{live: live},
		admins: func(ctx context.Context, id string) (bool, error) {
			return capabilities.HasCapability(ctx, id, identity.CapIdentityCreate)
		},
	}
}
