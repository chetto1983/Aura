package main

import (
	"context"
	"testing"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// stateBackend is a box backend that only answers the state question; every other verb is the
// embedded nil Backend's and would panic.
type stateBackend struct {
	usersandbox.Backend
	asked []usersandbox.BoxKind
}

func (b *stateBackend) BoxState(_ context.Context, _ string, kind usersandbox.BoxKind) (usersandbox.BoxState, error) {
	b.asked = append(b.asked, kind)
	return usersandbox.BoxStopped, nil
}

func boardOver(launcher mcp.BoxLauncher) mcpBoardAdapter {
	return mcpBoardAdapter{live: &liveMCPMount{handles: &runtimeToolHandles{MCPBox: launcher, MCPMounted: &mountedMCPServers{}}}}
}

func TestBoardBoxState(t *testing.T) {
	backend := &stateBackend{}
	board := boardOver(newSandboxMCPBox(usersandbox.NewSandboxRouter(backend, config.SandboxConfig{})))
	ctx := identityctx.WithIdentityID(context.Background(), "ada")
	for name, want := range map[string]usersandbox.BoxKind{"browser": usersandbox.Browser, "gridcraft": usersandbox.Shell} {
		entry, ok := mcpmanager.LookupCatalog(name)
		if !ok {
			t.Fatalf("no %s recipe", name)
		}
		backend.asked = nil
		state, inBox, err := board.BoxState(ctx, entry.Server)
		if err != nil || !inBox || state != usersandbox.BoxStopped || len(backend.asked) != 1 || backend.asked[0] != want {
			t.Errorf("%s: %q, inBox %v, %v, asked %v; want the %v box", name, state, inBox, err, backend.asked, want)
		}
	}
	mail, _ := mcpmanager.LookupCatalog("mail")
	if _, inBox, err := board.BoxState(ctx, mail.Server); inBox || err != nil {
		t.Errorf("mail: inBox %v, %v; want outside any box", inBox, err)
	}
}

func TestBoardBoxStateWithoutASandbox(t *testing.T) {
	entry, _ := mcpmanager.LookupCatalog("gridcraft")
	for name, board := range map[string]mcpBoardAdapter{
		"no launcher": boardOver(newSandboxMCPBox(nil)),
		"no live":     {},
	} {
		if _, inBox, err := board.BoxState(context.Background(), entry.Server); !inBox || err == nil {
			t.Errorf("%s: inBox %v, err %v; want a box server that cannot be asked about", name, inBox, err)
		}
	}
	if got := (mcpBoardAdapter{}).DeclaredTitle("x"); got != "" {
		t.Errorf("DeclaredTitle without a registry = %q", got)
	}
}

// A removed server's title goes with it: another server under its name is not shown as it.
func TestARemovedServerLeavesNoTitleBehind(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"srv": {Command: "srv-bin"}}})
	live := newTestLiveMount()
	live.handles.MCPMounted = &mountedMCPServers{}
	t.Cleanup(func() { _ = live.Close() })
	live.handles.MCPMounted.keep("srv", mcptools.NewMountedServer("srv", nil))
	kept := func() bool {
		_, ok := live.handles.MCPMounted.hosts.Load("srv")
		return ok
	}

	live.Unmount("srv")
	if !kept() {
		t.Fatal("switching a server off dropped what it declared")
	}
	if err := (mcpWriteAdapter{live: live}).RemoveServer(context.Background(), "admin", "srv"); err != nil {
		t.Fatalf("RemoveServer: %v", err)
	}
	if kept() {
		t.Fatal("a removed server is still remembered")
	}
}
