package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/mcpoauth"
)

// The keeper renews only runnable servers, so a sidecar disabled for longer than its token
// lives comes back with a dead grant for every person. The registry is shared, so one person's
// enable mounts it for all of them: the mount renews everyone's grant first. Renewing only the
// caller's left the others' calls failing on an expired token until the keeper's next tick
// (measured on the lab VM 2026-12-04: `mail` enabled 09:16:53, the second identity's calls
// refused at 09:17:47, its grant renewed at 09:19:31).
func TestMountNowRenewsEveryPersonsFirstPartyGrantFirst(t *testing.T) {
	clock := time.Unix(1_788_303_600, 0).UTC()
	keeper, _, store := testGrantKeeper(t, &clock, liveIdentities())
	if err := keeper.EnsureNow(t.Context()); err != nil {
		t.Fatalf("EnsureNow: %v", err)
	}
	clock = clock.Add(20 * time.Minute)
	live := newTestLiveMount()
	live.SetGrantKeeper(keeper)
	unreachable := mcp.ManagedServer{Type: mcp.ServerTypeStreamableHTTP, URL: "http://127.0.0.1:1/"}

	live.MountNow(identityctx.WithIdentityID(t.Context(), firstUserIdentity), "whatsapp", unreachable)

	for _, person := range []string{firstUserIdentity, secondUserIdentity} {
		grant, err := store.Load(identityctx.WithIdentityID(t.Context(), person), "whatsapp")
		if err != nil {
			t.Fatalf("%s holds no whatsapp grant after the enable: %v", person, err)
		}
		if grant.Expired(clock, 0) {
			t.Fatalf("%s still holds an expired whatsapp grant after the enable", person)
		}
	}
	for _, nobody := range []string{serviceIdentity, retiredIdentity} {
		if store.has(nobody, "whatsapp") {
			t.Fatalf("the enable minted a grant for %s, which is not an active person", nobody)
		}
	}
}

// An operator's install and enable wait on this mount. The compose budget for sidecars still
// starting at boot (AURA_MCP_MOUNT_TIMEOUT=180, 40 attempts) held an install's response for three
// minutes after its row was saved (measured on the VM 2026-09-23), and a cockpit that gave up
// never learnt the server existed: the next install of that name answered 409.
func TestMountNowTriesOnceWhateverTheBootBudget(t *testing.T) {
	withBootMountBudget(t)
	live := newTestLiveMount()
	server, starts := dyingStdioServer(t)

	live.MountNow(context.Background(), "slow", server)

	if got := starts(); got != 1 {
		t.Fatalf("server starts = %d, want exactly 1 on a request-path mount", got)
	}
	if live.Mounted("slow") {
		t.Fatal("a server that never completed its handshake is mounted")
	}
}

// An operator's disable cancels a mount of the same server still in its handshake rather than
// waiting out its budget, 180 s under compose (final review p3).
func TestUnmountCancelsAMountInItsHandshake(t *testing.T) {
	withBootMountBudget(t)
	live := newTestLiveMount()
	t.Cleanup(func() { _ = live.Close() })
	entered := make(chan struct{})
	live.open = func(_, handshakeCtx context.Context, _ *tools.Registry, _ string, _ mcp.ManagedServer, _ mcptools.MountOptions) (func() error, []string, *mcptools.MountedServer, error) {
		close(entered)
		<-handshakeCtx.Done()
		return nil, nil, nil, handshakeCtx.Err()
	}
	mounted := make(chan struct{})
	go func() {
		live.Mount(context.Background(), "memory", lateServer())
		close(mounted)
	}()
	waitDone(t, entered, "the mount never began its handshake")

	unmounted := make(chan struct{})
	go func() {
		live.Unmount("memory")
		close(unmounted)
	}()
	waitDone(t, unmounted, "Unmount waited out the mount's handshake")
	waitDone(t, mounted, "the cancelled mount never returned")
	if live.Mounted("memory") {
		t.Fatal("the cancelled mount left the server mounted")
	}
}

// withBootMountBudget sets the retry budget compose gives boot, shrunk to three attempts so a
// test that wrongly spends it still finishes in seconds.
func withBootMountBudget(t *testing.T) {
	t.Helper()
	t.Setenv("AURA_MCP_MOUNT_RETRY_ATTEMPTS", "3")
	t.Setenv("AURA_MCP_MOUNT_TIMEOUT", "180")
}

// newTestLiveMount resolves no grant owner: a test that needs one sets ownerContext.
func newTestLiveMount() *liveMCPMount {
	return newLiveMount(context.Background(), tools.NewRegistry(), &runtimeToolHandles{}, noGrantOwner)
}

// dyingStdioServer exits before the MCP handshake, a transport failure the boot budget retries;
// starts counts its launches, zero when it never started.
func dyingStdioServer(t *testing.T) (mcp.ManagedServer, func() int) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "starts")
	// sh reads a backslash as an escape, so a Windows path reaches it with forward slashes.
	server := mcp.ManagedServer{Command: "sh", Args: []string{"-c", "echo start >> " + filepath.ToSlash(log) + "; exit 1"}}
	return server, func() int {
		raw, err := os.ReadFile(log)
		if errors.Is(err, fs.ErrNotExist) {
			return 0
		}
		if err != nil {
			t.Fatalf("read the server's start log: %v", err)
		}
		return strings.Count(string(raw), "start")
	}
}

func TestOAuthMountDeferralIsLimitedToServeBootstrap(t *testing.T) {
	oauthServer := mcp.ManagedServer{
		Type:  mcp.ServerTypeStreamableHTTP,
		URL:   "http://127.0.0.1:8093/",
		Trust: mcp.ManagedTrust{Class: mcp.TrustRemoteHTTP},
	}
	if shouldDeferOAuthMount(context.Background(), oauthServer) {
		t.Fatal("ordinary chat and tool-pipe boots must mount OAuth servers synchronously")
	}
	if !shouldDeferOAuthMount(deferOAuthMountsUntilListener(context.Background()), oauthServer) {
		t.Fatal("serve bootstrap must defer OAuth until its listener can refresh a grant")
	}
}

func TestOAuthMountDeferralPreservesNonOAuthAndInvalidConfiguration(t *testing.T) {
	ctx := deferOAuthMountsUntilListener(context.Background())
	for name, server := range map[string]mcp.ManagedServer{
		"disabled": {
			Type: mcp.ServerTypeStreamableHTTP,
			URL:  "http://127.0.0.1:8093/",
			Env:  []string{"MCP_OAUTH_DISABLED=true"},
		},
		"static bearer": {
			Type: mcp.ServerTypeStreamableHTTP,
			URL:  "http://127.0.0.1:8093/",
			Env:  []string{"MCP_BEARER_TOKEN=fixture"},
		},
		"invalid confidential client": {
			Type: mcp.ServerTypeStreamableHTTP,
			URL:  "http://127.0.0.1:8093/",
			Env:  []string{"MCP_OAUTH_CLIENT_SECRET=fixture"},
		},
		"stdio": {Command: "fixture"},
	} {
		t.Run(name, func(t *testing.T) {
			if shouldDeferOAuthMount(ctx, server) {
				t.Fatal("server must remain on the synchronous mount path")
			}
		})
	}
}

// A slow remote MCP must not hold the appliance's required memory mount behind its
// network timeout. Within each ownership class the order stays deterministic.
func TestDeferredOAuthMountsPrioritizeFirstPartyServers(t *testing.T) {
	remote := mcp.ManagedServer{
		Type:  mcp.ServerTypeStreamableHTTP,
		URL:   "https://mcp.linear.app/mcp",
		Trust: mcp.ManagedTrust{Class: mcp.TrustRemoteHTTP},
	}
	policies := map[string]mcp.ManagedServer{
		"z-remote": remote,
		"memory":   firstPartyMemoryServer(t),
		"a-remote": remote,
	}

	got := deferredOAuthMountNames(policies)
	want := []string{"memory", "a-remote", "z-remote"}
	if !slices.Equal(got, want) {
		t.Fatalf("mount order = %v, want first-party servers before remote servers %v", got, want)
	}
}

type fakeOwnerStore struct {
	owners     []string
	ownerOfHit int
}

func (f *fakeOwnerStore) OwnersOf(_ context.Context, serverName string, candidates []string) ([]string, error) {
	out := make([]string, 0, len(f.owners))
	for _, candidate := range candidates {
		for _, owner := range f.owners {
			if candidate == owner {
				out = append(out, candidate)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: %q", mcpoauth.ErrNoGrant, serverName)
	}
	return out, nil
}

func (f *fakeOwnerStore) OwnerOf(ctx context.Context, serverName string, candidates []string) (string, error) {
	f.ownerOfHit++
	owners, err := f.OwnersOf(ctx, serverName, candidates)
	if err != nil {
		return "", err
	}
	if len(owners) > 1 {
		return "", fmt.Errorf("%w: %q", mcpoauth.ErrAmbiguousOwner, serverName)
	}
	return owners[0], nil
}

func firstPartyMemoryServer(t *testing.T) mcp.ManagedServer {
	t.Helper()
	recipe, ok := mcpmanager.LookupCatalog("memory")
	if !ok {
		t.Fatal("catalog lost the memory recipe")
	}
	return recipe.Server
}

// Enrolling a second person must not unmount Aura's own memory for everybody. The owner
// is the first candidate, and ListIdentities orders by created_at, so the pick is the
// deployment's oldest identity and it is the same on every boot.
func TestFirstPartyMountSurvivesSeveralGrantOwners(t *testing.T) {
	const oldest, newer = "b130c94d-a213-463a-a797-ec124104363a", "9f1c0f2e-1111-4b2a-9d3e-0f0a0b0c0d0e"
	store := &fakeOwnerStore{owners: []string{oldest, newer}}

	owner, err := mcpGrantOwner(context.Background(), store, "memory", firstPartyMemoryServer(t), []string{oldest, newer})
	if err != nil {
		t.Fatalf("mcpGrantOwner: %v", err)
	}
	if owner != oldest {
		t.Fatalf("owner = %q, want the oldest identity %q", owner, oldest)
	}
	if store.ownerOfHit != 0 {
		t.Fatal("a first-party server must not go through the single-owner lookup")
	}
	if _, err := mcpGrantOwner(context.Background(), store, "memory", firstPartyMemoryServer(t), []string{"33333333-3333-4333-8333-333333333333"}); !errors.Is(err, mcpoauth.ErrNoGrant) {
		t.Fatalf("err = %v, want ErrNoGrant when nobody holds one", err)
	}
}

// The ambiguity refusal is what stops one person's remote tools running on another
// person's token, and it must stay exactly as it was for everything Aura does not ship.
func TestThirdPartyMountStillRefusesTwoGrantOwners(t *testing.T) {
	const first, second = "b130c94d-a213-463a-a797-ec124104363a", "9f1c0f2e-1111-4b2a-9d3e-0f0a0b0c0d0e"
	store := &fakeOwnerStore{owners: []string{first, second}}
	remote := mcp.ManagedServer{
		Type: mcp.ServerTypeStreamableHTTP, URL: "https://mcp.linear.app/mcp",
		Source: "manual", Trust: mcp.ManagedTrust{Class: mcp.TrustRemoteHTTP},
	}

	if _, err := mcpGrantOwner(context.Background(), store, "linear", remote, []string{first, second}); !errors.Is(err, mcpoauth.ErrAmbiguousOwner) {
		t.Fatalf("err = %v, want ErrAmbiguousOwner", err)
	}
	owner, err := mcpGrantOwner(context.Background(), store, "linear", remote, []string{first})
	if err != nil || owner != first {
		t.Fatalf("mcpGrantOwner = (%q, %v), want (%q, nil)", owner, err, first)
	}
}

// A boot with no MCP server at all still makes the memory context, so a memory server mounted live
// afterwards reaches the turn preload, which holds the pointer from boot, without a restart.
func TestAMemoryMountedAfterABootWithNoMCPReachesTheContextHeldFromBoot(t *testing.T) {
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
	if bound.mountedClient() != nil {
		t.Fatal("a client before any mount")
	}

	live := newLiveMount(context.Background(), reg, &handles, noGrantOwner)
	host := mcptools.NewMountedServer("memory", nil)
	live.open = func(context.Context, context.Context, *tools.Registry, string, mcp.ManagedServer, mcptools.MountOptions) (func() error, []string, *mcptools.MountedServer, error) {
		return func() error { return nil }, nil, host, nil
	}
	live.Mount(context.Background(), "memory", mcp.ManagedServer{Type: mcp.ServerTypeStreamableHTTP, URL: "http://memory/mcp/", Source: mcp.SourceRecipeMemory})
	if bound.mountedClient() != host {
		t.Fatal("the live memory mount did not reach the context held from boot")
	}
}
