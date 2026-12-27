package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/mcpoauth"
)

// remoteMCP is a real remote MCP server that writes down the headers of each request.
type remoteMCP struct {
	*httptest.Server

	mu   sync.Mutex
	down bool
	seen []http.Header
	// elsewhere is every path asked for that is not the server's own.
	elsewhere []string
}

func (r *remoteMCP) setDown(down bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.down = down
}

func (r *remoteMCP) requests() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.seen)
}

// carrying counts the requests whose header had this value, "" for those without it.
func (r *remoteMCP) carrying(header, value string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, seen := range r.seen {
		if seen.Get(header) == value {
			n++
		}
	}
	return n
}

// newRemoteMCP lets in the requests admits says yes to and asks a consent of the others.
func newRemoteMCP(t *testing.T, admits func(*http.Request) bool) *remoteMCP {
	t.Helper()
	srv := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "remote", Version: "1"}, nil)
	srv.AddTool(&sdkmcp.Tool{Name: "look", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "seen"}}}, nil
		})
	answer := sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return srv }, nil)
	remote := &remoteMCP{}
	remote.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remote.mu.Lock()
		remote.seen = append(remote.seen, r.Header.Clone())
		if r.URL.Path != "/mcp" {
			remote.elsewhere = append(remote.elsewhere, r.URL.Path)
		}
		down := remote.down
		remote.mu.Unlock()
		switch {
		case down:
			w.WriteHeader(http.StatusBadGateway)
		case !admits(r):
			w.Header().Set("WWW-Authenticate", `Bearer realm="x"`)
			w.WriteHeader(http.StatusUnauthorized)
		default:
			answer.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(func() {
		remote.CloseClientConnections()
		remote.Close()
	})
	return remote
}

func anyone(*http.Request) bool { return true }
func nobody(*http.Request) bool { return false }

func (r *remoteMCP) managed(env ...string) mcp.ManagedServer {
	return mcp.ManagedServer{
		Type: mcp.ServerTypeStreamableHTTP, URL: r.URL + "/mcp", Env: env,
		Source: "manual:http", Trust: mcp.ManagedTrust{Class: mcp.TrustRemoteHTTP},
	}
}

// restartedMount is a live mounter as a restart leaves it: servers in the registry, two people,
// and the grants they stored. The clock is the test's.
func restartedMount(t *testing.T, stored *fakeGrantStore, servers map[string]mcp.ManagedServer) (*liveMCPMount, *lateClock) {
	t.Helper()
	withLoopbackMCPEgress(t)
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: servers}))
	grantsOnce.Do(func() {})
	previous := grants
	grants = stored
	t.Cleanup(func() { grants = previous })

	clock := &lateClock{asleep: make(chan time.Duration), wakeUp: make(chan struct{})}
	live := newTestLiveMount()
	live.sleep = clock.sleep
	live.ownerContext = func(ctx context.Context, name string, server mcp.ManagedServer) (context.Context, error) {
		people := []string{firstUserIdentity, secondUserIdentity}
		owners := &fakeOwnerStore{}
		for _, person := range people {
			if stored.has(person, name) {
				owners.owners = append(owners.owners, person)
			}
		}
		return mcpMountOwner(ctx, owners, name, server, people)
	}
	t.Cleanup(func() { _ = live.Close() })
	return live, clock
}

func storeGrant(t *testing.T, stored *fakeGrantStore, person, server, token string) {
	t.Helper()
	err := stored.Save(identityctx.WithIdentityID(t.Context(), person), mcpoauth.Grant{
		ServerName: server, AccessToken: token, TokenType: "Bearer",
		ClientInfo: []byte(`{"client_id":"aura","token_endpoint":"http://127.0.0.1:1/token"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A server that takes no login, or takes a key in a header, has no grant to be mounted with after
// a restart. On the lab VM a maps server keyed that way was gone after every one, while its page
// said "Pronto".
func TestARestartMountsAServerNobodyHoldsAGrantFor(t *testing.T) {
	open := newRemoteMCP(t, anyone)
	keyed := newRemoteMCP(t, func(r *http.Request) bool { return r.Header.Get("X-Api-Key") == "k" })
	servers := map[string]mcp.ManagedServer{"open": open.managed(), "maps": keyed.managed("MCP_HEADER_X-Api-Key=k")}
	live, _ := restartedMount(t, newFakeGrantStore(), servers)

	live.mountDeferred(t.Context(), servers)

	for name, remote := range map[string]*remoteMCP{"open": open, "maps": keyed} {
		if !live.Mounted(name) || live.Mounting(name) {
			t.Errorf("%s: mounted %v, mounting %v after the restart", name, live.Mounted(name), live.Mounting(name))
		}
		if all, bare := remote.requests(), remote.carrying("Authorization", ""); all == 0 || all != bare {
			t.Errorf("%s: %d of %d requests carried no grant, want every one", name, bare, all)
		}
	}
	if keyed.carrying("X-Api-Key", "k") != keyed.requests() {
		t.Error("a request to maps went without its stored key")
	}
	if open.carrying("X-Api-Key", "") != open.requests() {
		t.Error("the key of maps went to another server")
	}
}

func TestARestartLeavesAServerThatWantsAConsentUnmounted(t *testing.T) {
	remote := newRemoteMCP(t, nobody)
	servers := map[string]mcp.ManagedServer{"linear": remote.managed()}
	live, _ := restartedMount(t, newFakeGrantStore(), servers)
	logs := captureLogs(t)

	live.mountDeferred(t.Context(), servers)

	if live.Mounted("linear") || live.Mounting("linear") {
		t.Fatalf("mounted %v, mounting %v; want neither before a consent", live.Mounted("linear"), live.Mounting("linear"))
	}
	if remote.requests() == 0 || len(remote.elsewhere) != 0 {
		t.Errorf("%d requests, and to %v; want the server asked, and no discovery or client registration", remote.requests(), remote.elsewhere)
	}
	if got := strings.Count(logs(), "level=WARN"); got != 1 {
		t.Errorf("warnings = %d, want one line saying it is not mounted:\n%s", got, logs())
	}
}

// Every person is given a grant for Aura's own servers, so one without any is not ready yet.
func TestARestartDoesNotTryAFirstPartyServerWithNoOwner(t *testing.T) {
	servers := map[string]mcp.ManagedServer{"memory": firstPartyMemoryServer(t)}
	live, _ := restartedMount(t, newFakeGrantStore(), servers)
	sidecar := &fakeSidecar{}
	live.open = sidecar.open

	live.mountDeferred(t.Context(), servers)

	if got := sidecar.counts().opens; got != 0 || live.Mounted("memory") || live.Mounting("memory") {
		t.Fatalf("opens = %d, mounted %v, mounting %v; want it left alone", got, live.Mounted("memory"), live.Mounting("memory"))
	}
}

func TestAServerWithNoGrantThatIsDownAtBootMountsLate(t *testing.T) {
	remote := newRemoteMCP(t, anyone)
	remote.setDown(true)
	servers := map[string]mcp.ManagedServer{"maps": remote.managed()}
	live, clock := restartedMount(t, newFakeGrantStore(), servers)
	withBootMountBudget(t)
	open, attempts := live.open, 0
	live.open = func(processCtx, handshakeCtx context.Context, reg *tools.Registry, name string, server mcp.ManagedServer, opts mcptools.MountOptions) (func() error, []string, *mcptools.MountedServer, error) {
		attempts++
		return open(processCtx, handshakeCtx, reg, name, server, opts)
	}

	live.mountDeferred(t.Context(), servers)
	if attempts != 1 {
		t.Errorf("attempts at boot = %d, want one whatever the boot budget", attempts)
	}
	clock.waitAsleep(t, lateMountDelay(0))
	if live.Mounted("maps") || !live.Mounting("maps") {
		t.Fatalf("mounted %v, mounting %v; want it still to come", live.Mounted("maps"), live.Mounting("maps"))
	}
	remote.setDown(false)
	clock.wake(t)

	eventually(t, func() bool { return live.Mounted("maps") && !live.Mounting("maps") }, "it never mounted once the server answered")
}

func TestALateMountStopsAtAConsentNobodyGave(t *testing.T) {
	remote := newRemoteMCP(t, nobody)
	remote.setDown(true)
	servers := map[string]mcp.ManagedServer{"linear": remote.managed()}
	live, clock := restartedMount(t, newFakeGrantStore(), servers)

	live.mountDeferred(t.Context(), servers)
	clock.waitAsleep(t, lateMountDelay(0))
	remote.setDown(false)
	clock.wake(t)

	eventually(t, func() bool { return !live.Mounting("linear") }, "the loop went on asking a server that wants a consent")
	if live.Mounted("linear") {
		t.Fatal("mounted without the consent it asked for")
	}
}

// The mount is everyone's; the grant a call carries is the caller's own, or none.
func TestAMountWithNoGrantStillResolvesEachPersonsOwn(t *testing.T) {
	remote := newRemoteMCP(t, anyone)
	servers := map[string]mcp.ManagedServer{"linear": remote.managed()}
	stored := newFakeGrantStore()
	live, _ := restartedMount(t, stored, servers)
	live.mountDeferred(t.Context(), servers)
	tool, ok := live.reg.Get("linear__look")
	if !ok {
		t.Fatal("the server's tool is not registered")
	}
	storeGrant(t, stored, secondUserIdentity, "linear", "second-token")

	for _, call := range []struct{ person, header string }{
		{secondUserIdentity, "Bearer second-token"},
		{firstUserIdentity, ""},
	} {
		carried, all := remote.carrying("Authorization", call.header), remote.requests()
		ctx := tools.WithToolCallContext(identityctx.WithIdentityID(t.Context(), call.person), "sess", "call-1", t.TempDir(), 2048)
		if _, err := tool.Execute(ctx, []byte(`{}`)); err != nil {
			t.Fatalf("%s: %v", call.person, err)
		}
		carried, all = remote.carrying("Authorization", call.header)-carried, remote.requests()-all
		if all == 0 || carried != all {
			t.Errorf("%s: %d of %d requests carried Authorization %q, want every one", call.person, carried, all, call.header)
		}
	}
}

func TestARestartMountsWithTheOneStoredGrant(t *testing.T) {
	remote := newRemoteMCP(t, func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer second-token" })
	servers := map[string]mcp.ManagedServer{"linear": remote.managed()}
	stored := newFakeGrantStore()
	storeGrant(t, stored, secondUserIdentity, "linear", "second-token")
	live, _ := restartedMount(t, stored, servers)

	live.mountDeferred(t.Context(), servers)

	if _, owner := live.OwnedHost("linear"); !live.Mounted("linear") || owner != secondUserIdentity {
		t.Fatalf("mounted %v as %q, want it as the person who authorized it", live.Mounted("linear"), owner)
	}
}

// Two people's grants are nobody's to choose between, which is not the same as no grant.
func TestARestartStillRefusesTwoOwners(t *testing.T) {
	remote := newRemoteMCP(t, anyone)
	servers := map[string]mcp.ManagedServer{"linear": remote.managed()}
	stored := newFakeGrantStore()
	storeGrant(t, stored, firstUserIdentity, "linear", "first-token")
	storeGrant(t, stored, secondUserIdentity, "linear", "second-token")
	live, _ := restartedMount(t, stored, servers)

	live.mountDeferred(t.Context(), servers)

	if got := remote.requests(); got != 0 || live.Mounted("linear") {
		t.Fatalf("requests = %d, mounted %v; want the server left alone", got, live.Mounted("linear"))
	}
}

func TestMountOwnerBindsNobodyWhenItCannotTell(t *testing.T) {
	down := errors.New("postgres is down")
	ctx, err := mcpMountOwner(t.Context(), unreadableOwners{down}, "linear", lateServer(), []string{firstUserIdentity})
	if !errors.Is(err, down) || identityctx.IdentityID(ctx) != "" {
		t.Errorf("identity %q, err %v; want nobody, and the failure", identityctx.IdentityID(ctx), err)
	}
	ctx, err = mcpMountOwner(t.Context(), &fakeOwnerStore{}, "linear", lateServer(), nil)
	if err != nil || identityctx.IdentityID(ctx) != "" {
		t.Errorf("identity %q, err %v; want nobody on an appliance with no person yet", identityctx.IdentityID(ctx), err)
	}
}

type unreadableOwners struct{ err error }

func (u unreadableOwners) OwnersOf(context.Context, string, []string) ([]string, error) {
	return nil, u.err
}

func (u unreadableOwners) OwnerOf(context.Context, string, []string) (string, error) {
	return "", u.err
}

// A tool is registered under its server's name with the characters a model refuses replaced.
func TestMountedFindsAServerWhoseNameIsRewritten(t *testing.T) {
	remote := newRemoteMCP(t, anyone)
	servers := map[string]mcp.ManagedServer{"my.maps": remote.managed()}
	live, _ := restartedMount(t, newFakeGrantStore(), servers)
	admin := identityctx.WithIdentityID(t.Context(), firstUserIdentity)

	live.MountNow(admin, "my.maps", servers["my.maps"])
	live.MountNow(admin, "my.maps", servers["my.maps"])
	if !live.Mounted("my.maps") {
		t.Fatal("a mounted server is said not to be")
	}
	live.Unmount("my.maps")
	if live.Mounted("my.maps") || live.reg.HasPrefix("my_maps__") {
		t.Fatal("its tools stayed after it was unmounted")
	}
}
