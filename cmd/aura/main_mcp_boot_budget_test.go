package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/mcp"
)

// Under serve, a boot-path server that never answers holds the boot, and so aura's /healthz,
// for one attempt within requestMountTimeout, and is handed to the late mount; every other boot
// has no late mount and keeps AURA_MCP_MOUNT_TIMEOUT and its retries (final review f1).
func TestBootMountBudget(t *testing.T) {
	withMemoryMCPRegistry(t)
	t.Setenv("AURA_MCP_MOUNT_TIMEOUT", "180")
	t.Setenv("AURA_MCP_MOUNT_RETRY_ATTEMPTS", "40")
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"bearer": bearerServer()}}))
	// The fake reads the handshake's deadline and fails at once, so the budget is measured
	// without waiting it out. Its first failure is a transport one, which the retry policy
	// retries; its second is not, which ends the retries.
	var (
		budget time.Duration
		calls  int
	)
	withBootMount(t, func(_, handshakeCtx context.Context, _ *tools.Registry, _ string, _ mcp.ManagedServer, _ mcptools.MountOptions) (func() error, []string, *mcptools.MountedServer, error) {
		calls++
		if calls > 1 {
			return nil, nil, nil, errors.New("the server refuses the handshake")
		}
		deadline, bounded := handshakeCtx.Deadline()
		if !bounded {
			t.Error("the boot mount's handshake has no deadline")
		}
		budget = time.Until(deadline)
		return nil, nil, nil, fmt.Errorf("%w: connection refused", mcp.ErrTransport)
	})

	for _, tc := range []struct {
		name   string
		serve  bool
		want   time.Duration
		calls  int
		handed []string
	}{
		{name: "serve", serve: true, want: requestMountTimeout, calls: 1, handed: []string{"bearer"}},
		{name: "every other boot", serve: false, want: 180 * time.Second, calls: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls = 0
			var handed []string
			ctx := context.Background()
			if tc.serve {
				ctx = withOnMountFailed(ctx, func(name string) { handed = append(handed, name) })
			}
			_, _, closers, err := buildRegistryWithMCP(ctx, config.LoadDB(), nil, nil, nil, nil)
			if err != nil {
				t.Fatalf("buildRegistryWithMCP: %v", err)
			}
			_ = closeMCPServers(closers)
			// The deadline is read a moment after it is set; ten seconds of slack still tells
			// 15 s from 180 s.
			if budget > tc.want || budget < tc.want-10*time.Second {
				t.Fatalf("the boot mount's budget = %v, want %v", budget, tc.want)
			}
			// One attempt under serve: a box server's first start detaches from the deadline
			// (withFirstStart), so a retry there would buy a fresh 30 s.
			if calls != tc.calls {
				t.Fatalf("attempts = %d, want %d", calls, tc.calls)
			}
			if !slices.Equal(handed, tc.handed) {
				t.Fatalf("handed over %v, want %v", handed, tc.handed)
			}
		})
	}
}

// Serve's boot loop hands each server it could not mount to the late mount; every other
// boot sets no hook and hands nothing.
func TestBootMountFailureIsHandedOver(t *testing.T) {
	withMemoryMCPRegistry(t)
	withLoopbackMCPEgress(t)
	t.Setenv("AURA_MCP_MOUNT_RETRY_ATTEMPTS", "1")
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"bearer": bearerServer()}}))

	var handed []string
	ctx := withOnMountFailed(context.Background(), func(name string) { handed = append(handed, name) })
	_, _, closers, err := buildRegistryWithMCP(ctx, config.LoadDB(), nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("buildRegistryWithMCP: %v", err)
	}
	_ = closeMCPServers(closers)
	if len(handed) != 1 || handed[0] != "bearer" {
		t.Fatalf("handed over %v, want the unreachable server", handed)
	}
	if onMountFailedFrom(context.Background()) != nil {
		t.Fatal("a boot with no hook set found one")
	}
}

// bearerServer is a remote server with a bearer, so the boot loop mounts it rather than leave
// it to OAuth after the listener; nothing listens at its address.
func bearerServer() mcp.ManagedServer {
	return mcp.ManagedServer{
		Type: mcp.ServerTypeStreamableHTTP, URL: "http://127.0.0.1:1/mcp", Env: []string{"MCP_BEARER_TOKEN=fixture"},
		Source: "manual:http", Trust: mcp.ManagedTrust{Class: mcp.TrustRemoteHTTP},
	}
}

// withBootMount makes the boot loop open managed servers through open for the rest of the test.
func withBootMount(t *testing.T, open managedMountFunc) {
	t.Helper()
	openBootMount = open
	t.Cleanup(func() { openBootMount = mcptools.MountManagedServerWithOptions })
}
