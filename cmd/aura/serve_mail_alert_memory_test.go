package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

// Ruling 14: a boot with no MCP server at all still makes the memory context, so a memory server
// mounted live afterwards reaches the alerts' memory arm, bound at boot, without a restart.
func TestAMemoryMountedAfterABootWithNoMCPReachesTheAlertsArm(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{}}))
	reg, handles, closers, err := buildRegistryWithMCP(context.Background(), config.LoadDB(), nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("buildRegistryWithMCP: %v", err)
	}
	defer func() { _ = closeMCPServers(closers) }()
	bound := handles.MemoryContext
	if bound == nil {
		t.Fatal("a boot with no MCP server made no memory context")
	}
	pool, err := pgxpool.New(context.Background(), "postgres://unused:unused@127.0.0.1:1/unused")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	chat := &chatEnv{pool: pool, cfg: &config.Config{}, reg: reg, toolHandles: handles}
	ticker, ok := mailAlertHandler(chat).Watch.(mailAlertTicker)
	if !ok {
		t.Fatal("no ticker")
	}
	ctx := identityctx.WithIdentityID(context.Background(), alertOwner)
	if _, err := ticker.watch.Memory(ctx, "anna@example.com", time.Now()); !errors.Is(err, gofermail.ErrNotConfigured) {
		t.Fatalf("before the mount: %v", err)
	}

	live := newLiveMount(context.Background(), chat.reg, &chat.toolHandles, noGrantOwner)
	host := mcptools.NewMountedServer("memory", nil)
	live.open = func(context.Context, context.Context, *tools.Registry, string, mcp.ManagedServer, mcptools.MountOptions) (func() error, []string, *mcptools.MountedServer, error) {
		return func() error { return nil }, nil, host, nil
	}
	live.Mount(context.Background(), "memory", mcp.ManagedServer{Type: mcp.ServerTypeStreamableHTTP, URL: "http://memory/mcp/", Source: mcp.SourceRecipeMemory})
	if bound.mountedClient() != host {
		t.Fatal("the live memory mount did not reach the context the alerts' arm was bound to")
	}
	// The test host has no session, so the call fails; it fails at the mount, not as absent.
	if _, err := ticker.watch.Memory(ctx, "anna@example.com", time.Now()); err == nil || errors.Is(err, gofermail.ErrNotConfigured) {
		t.Fatalf("after the mount the arm still finds no memory: %v", err)
	}
}
