package main

import (
	"context"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/browsercontrol"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

func TestMCPMountOptionsCarryTheViewsAndTheFileSink(t *testing.T) {
	handles := &runtimeToolHandles{MCPViews: mcp.NewViewCatalog(), MCPFiles: &tools.MCPFileSink{}}

	opts := mcpMountOptions(context.Background(), true, mcp.ManagedServer{URL: "https://mcp.example/mcp"}, handles)

	if opts.Views != handles.MCPViews || opts.Files != handles.MCPFiles {
		t.Fatalf("mount options = %+v, want the handles' views and file sink", opts)
	}
}

// The sandbox router reaches every managed mount as the browser recipe's host side: admission
// before a call, download collection after it.
func TestMCPMountOptionsCarryTheBrowserBox(t *testing.T) {
	handles := &runtimeToolHandles{BrowserBox: usersandbox.NewSandboxRouter(nil, config.SandboxConfig{})}
	opts := mcpMountOptions(context.Background(), true, mcp.ManagedServer{URL: "https://mcp.example/mcp"}, handles)
	if opts.BrowserBox != handles.BrowserBox {
		t.Fatalf("mount options browser box = %v, want the handles' router", opts.BrowserBox)
	}
}

// A mount writes a person's card on the clock their chat reads (runner.turnLocation): the profile's
// zone, else the deployment's; a zone that means nothing reads as UTC there, and so here.
func TestMCPMountOptionsCarryTheClockOfThePerson(t *testing.T) {
	const person = "11111111-1111-4111-8111-111111111111"
	added := time.Date(2026, 12, 27, 13, 20, 0, 0, time.UTC)
	for name, tc := range map[string]struct{ zone, want string }{
		"a profile with a zone": {"America/New_York", "08:20"},
		"one without":           {"", "14:20"},
		"an unknown zone":       {"Mars/Olympus", "13:20"},
	} {
		t.Run(name, func(t *testing.T) {
			profiles := stubProfiles{zone: tc.zone}
			clock := profileLocale{profiles: profiles, deployment: tools.LocationOrUTC("Europe/Rome")}
			opts := mcpMountOptions(t.Context(), true, mcp.ManagedServer{URL: "https://mcp.example/mcp"}, &runtimeToolHandles{Zone: clock.Location})
			if got := added.In(opts.Zone(t.Context(), person)).Format("15:04"); got != tc.want {
				t.Fatalf("the card reads %s, want %s", got, tc.want)
			}
			chat := runner.New(runner.Deps{Timezone: "Europe/Rome", Profiles: chatProfiles{profiles}})
			if got := added.In(chat.Location(identityctx.WithIdentityID(t.Context(), person))).Format("15:04"); got != tc.want {
				t.Fatalf("the chat's clock reads %s, want the card's %s", got, tc.want)
			}
		})
	}
}

// chatProfiles is stubProfiles as the runner reads it.
type chatProfiles struct{ stubProfiles }

func (chatProfiles) ProfileBlock(context.Context, string) string { return "" }

func TestBuildRegistryWithMCP_HandsMountsTheDeploymentsZone(t *testing.T) {
	withMemoryMCPRegistry(t)
	_, handles, closers, err := buildRegistryWithMCP(t.Context(), &config.Config{RunDir: t.TempDir(), Timezone: "Asia/Tokyo"}, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, closer := range closers {
			_ = closer()
		}
	}()
	if handles.Zone == nil || handles.Zone(t.Context(), "").String() != "Asia/Tokyo" {
		t.Fatal("with no database the zone is not the deployment's")
	}
}

// The live view's registry reaches every managed mount, and a nil one reaches it as a nil
// interface: a typed nil would read as wired to the bridge and panic on its first lock.
func TestMCPMountOptionsCarryTheBrowserControl(t *testing.T) {
	handles := &runtimeToolHandles{Browser: &browsercontrol.Registry{}}
	opts := mcpMountOptions(context.Background(), true, mcp.ManagedServer{URL: "https://mcp.example/mcp"}, handles)
	if opts.Browser != handles.Browser {
		t.Fatalf("mount options browser = %v, want the handles' registry", opts.Browser)
	}
	none := mcpMountOptions(context.Background(), true, mcp.ManagedServer{URL: "https://mcp.example/mcp"}, &runtimeToolHandles{})
	if none.Browser != nil {
		t.Fatalf("handles with no registry produced %#v, want a nil interface", none.Browser)
	}
}

func TestBuildRegistryWithMCP_HandsMountsTheBoxFileSink(t *testing.T) {
	withMemoryMCPRegistry(t)
	router := usersandbox.NewSandboxRouter(nil, config.SandboxConfig{})

	_, handles, closers, err := buildRegistryWithMCP(context.Background(), config.LoadDB(), nil, nil, router, nil)
	if err != nil {
		t.Fatalf("buildRegistryWithMCP: %v", err)
	}
	defer func() { _ = closeMCPServers(closers) }()

	requireFileSinkOver(t, handles, router)
}

// A server mounted live (an operator's install, a completed authorization) reads its sink
// off the boot handles, so the sink must exist even when boot mounted nothing and left
// buildRegistryWithMCP through its empty-set early return.
func TestBuildRegistryWithMCP_NoBootServersStillHandsLiveMountsTheFileSink(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{}))
	router := usersandbox.NewSandboxRouter(nil, config.SandboxConfig{})

	_, handles, closers, err := buildRegistryWithMCP(context.Background(), config.LoadDB(), nil, nil, router, nil)
	if err != nil {
		t.Fatalf("buildRegistryWithMCP: %v", err)
	}
	defer func() { _ = closeMCPServers(closers) }()

	if len(closers) != 0 {
		t.Fatalf("boot mounted %d servers, want none: the early return is what this test pins", len(closers))
	}
	requireFileSinkOver(t, handles, router)
}

func requireFileSinkOver(t *testing.T, handles runtimeToolHandles, router *usersandbox.SandboxRouter) {
	t.Helper()
	sink, ok := handles.MCPFiles.(*tools.MCPFileSink)
	if !ok || sink.Router != router {
		t.Fatalf("MCPFiles = %#v, want an MCPFileSink over the boot router", handles.MCPFiles)
	}
}

func TestEveryRuntimeMountCarriesTheElicitationFallback(t *testing.T) {
	consent := newElicitationConsent()
	handles := &runtimeToolHandles{MCPFiles: &tools.MCPFileSink{}, Elicitation: consent}

	managed := mcpMountOptions(context.Background(), true, mcp.ManagedServer{URL: "https://mcp.example/mcp"}, handles)
	stdio := stdioMountOptions(handles)

	if managed.Elicitation != consent || stdio.Elicitation != consent {
		t.Fatalf("managed=%v stdio=%v, want both mounts handed the fallback consent", managed.Elicitation, stdio.Elicitation)
	}
	if stdio.Files != handles.MCPFiles {
		t.Fatalf("stdio options lost the file sink: %+v", stdio)
	}
}

// Live mounts read the consent off the boot handles, so it must be there even when
// boot mounted nothing and left through the empty-set early return.
func TestBuildRegistryWithMCP_NoBootServersStillHandsLiveMountsTheConsent(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{}))
	consent := newElicitationConsent()

	_, handles, closers, err := buildRegistryWithMCP(context.Background(), config.LoadDB(), nil, nil, nil, consent)
	if err != nil {
		t.Fatalf("buildRegistryWithMCP: %v", err)
	}
	defer func() { _ = closeMCPServers(closers) }()

	if handles.Elicitation != consent {
		t.Fatalf("handles.Elicitation = %v, want the consent boot was given", handles.Elicitation)
	}
}
