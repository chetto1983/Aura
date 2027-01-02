package main

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

// accountsMCP is a real remote server with one account per token: whoami answers with the account,
// and each account has a tool the other does not. slow holds first's call until released.
type accountsMCP struct {
	*httptest.Server
	entered, release chan struct{}
}

func newAccountsMCP(t *testing.T) *accountsMCP {
	t.Helper()
	remote := &accountsMCP{entered: make(chan struct{}), release: make(chan struct{})}
	account := func(who string) *sdkmcp.Server {
		srv := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "accounts", Version: "1"}, nil)
		say := func(text string) sdkmcp.ToolHandler {
			return func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
				return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: text}}}, nil
			}
		}
		schema := map[string]any{"type": "object"}
		srv.AddTool(&sdkmcp.Tool{Name: "whoami", InputSchema: schema}, say("account of "+who))
		srv.AddTool(&sdkmcp.Tool{Name: "only_" + who, InputSchema: schema}, say("extra of "+who))
		srv.AddTool(&sdkmcp.Tool{Name: "slow", InputSchema: schema},
			func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
				close(remote.entered)
				<-remote.release
				return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "finished"}}}, nil
			})
		return srv
	}
	accounts := map[string]*sdkmcp.Server{"Bearer first-token": account("first"), "Bearer second-token": account("second")}
	answer := sdkmcp.NewStreamableHTTPHandler(func(r *http.Request) *sdkmcp.Server {
		return accounts[r.Header.Get("Authorization")]
	}, nil)
	remote.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if accounts[r.Header.Get("Authorization")] == nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="x"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		answer.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		remote.CloseClientConnections()
		remote.Close()
		endSessions(slices.Collect(maps.Values(accounts))...)
	})
	return remote
}

func (r *accountsMCP) managed() mcp.ManagedServer {
	return mcp.ManagedServer{
		Type: mcp.ServerTypeStreamableHTTP, URL: r.URL + "/mcp",
		Source: "custom", Trust: mcp.ManagedTrust{Class: mcp.TrustRemoteHTTP},
	}
}

func callAs(t *testing.T, live *liveMCPMount, person, tool string) (string, error) {
	t.Helper()
	found, ok := live.reg.Get(tool)
	if !ok {
		t.Fatalf("%s is not registered", tool)
	}
	ctx := tools.WithToolCallContext(identityctx.WithIdentityID(t.Context(), person), "sess", "call-1", t.TempDir(), 2048)
	res, err := found.Execute(ctx, []byte(`{}`))
	return res.Preview, err
}

func requireOwnAccounts(t *testing.T, live *liveMCPMount) {
	t.Helper()
	for person, account := range map[string]string{firstUserIdentity: "account of first", secondUserIdentity: "account of second"} {
		if got, err := callAs(t, live, person, "linear__whoami"); err != nil || !strings.Contains(got, account) {
			t.Errorf("%s got %q, %v; want %q", person, got, err, account)
		}
	}
}

// The administrator adds one Linear and each person links their own account. After a restart each
// must still reach their own, and neither keeps the server from the other.
func TestTwoPeoplesAccountsOfOneServerSurviveARestart(t *testing.T) {
	remote := newAccountsMCP(t)
	servers := map[string]mcp.ManagedServer{"linear": remote.managed()}
	stored := newFakeGrantStore()
	storeGrant(t, stored, firstUserIdentity, "linear", remote.URL+"/mcp", "first-token")
	storeGrant(t, stored, secondUserIdentity, "linear", remote.URL+"/mcp", "second-token")
	live, _ := restartedMount(t, stored, servers)

	live.mountDeferred(t.Context(), servers)

	if !live.Mounted("linear") {
		t.Fatal("two people's accounts left the server unmounted for everybody")
	}
	requireOwnAccounts(t, live)
	if got, err := callAs(t, live, secondUserIdentity, "linear__only_first"); err == nil && strings.Contains(got, "extra of first") {
		t.Errorf("the second person ran a tool only the first one's account has: %q", got)
	}
}

// Linking an account must not end what somebody else is doing with theirs.
func TestLinkingAnAccountLeavesTheOthersCallsAlone(t *testing.T) {
	remote := newAccountsMCP(t)
	servers := map[string]mcp.ManagedServer{"linear": remote.managed()}
	stored := newFakeGrantStore()
	storeGrant(t, stored, firstUserIdentity, "linear", remote.URL+"/mcp", "first-token")
	live, _ := restartedMount(t, stored, servers)
	live.mountDeferred(t.Context(), servers)
	if _, err := callAs(t, live, secondUserIdentity, "linear__whoami"); err == nil {
		t.Fatal("a person with no account of their own was answered")
	}

	type answer struct {
		text string
		err  error
	}
	done := make(chan answer, 1)
	go func() {
		text, err := callAs(t, live, firstUserIdentity, "linear__slow")
		done <- answer{text, err}
	}()
	<-remote.entered
	storeGrant(t, stored, secondUserIdentity, "linear", remote.URL+"/mcp", "second-token")
	live.Authorized(identityctx.WithIdentityID(t.Context(), secondUserIdentity), "linear", servers["linear"])
	close(remote.release)

	select {
	case got := <-done:
		if got.err != nil || !strings.Contains(got.text, "finished") {
			t.Errorf("the first person's call ended with %q, %v", got.text, got.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the first person's call never ended")
	}
	requireOwnAccounts(t, live)
}
