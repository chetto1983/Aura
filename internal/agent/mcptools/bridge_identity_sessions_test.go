package mcptools

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

func TestIdentitySessionPoolNeverSharesAnOAuthSession(t *testing.T) {
	var mu sync.Mutex
	opens := map[string]int{}
	var serverSessions []*sdkmcp.ServerSession

	connect := func(_ context.Context, hctx context.Context, options mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
		owner := identityctx.IdentityID(hctx)
		mu.Lock()
		opens[owner]++
		mu.Unlock()

		server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fixture", Version: "0.0.1"}, nil)
		server.AddTool(&sdkmcp.Tool{Name: "whoami", InputSchema: map[string]any{"type": "object"}},
			func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
				return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: owner}}}, nil
			})
		clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
		serverSession, err := server.Connect(hctx, serverTransport, nil)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		serverSessions = append(serverSessions, serverSession)
		mu.Unlock()
		options.Sending = []sdkmcp.Middleware{IdentityBindingMiddleware(owner)}
		return connectClient(hctx, clientTransport, options)
	}

	parent := NewMountedServer("remote", nil)
	pool := newIdentitySessionPool(parent, connect, t.Context())
	parent.identityPool = pool
	ctxA := identityctx.WithIdentityID(t.Context(), "identity-a")
	_, advertised, err := pool.openInitial(ctxA)
	if err != nil {
		t.Fatalf("open initial: %v", err)
	}
	if _, err := bridgeFromAdvertisedWithPolicy("remote", parent, advertised, bridgePolicy{identityScoped: true}); err != nil {
		t.Fatalf("bridge: %v", err)
	}
	parent.trackAcceptedTools(advertised)
	t.Cleanup(func() {
		_ = parent.Close()
		mu.Lock()
		sessions := append([]*sdkmcp.ServerSession(nil), serverSessions...)
		mu.Unlock()
		for _, session := range sessions {
			_ = session.Close()
		}
	})

	for _, tc := range []struct{ identity, want string }{
		{identity: "identity-a", want: "identity-a"},
		{identity: "identity-b", want: "identity-b"},
		{identity: "identity-a", want: "identity-a"},
		{identity: "identity-b", want: "identity-b"},
	} {
		ctx := identityctx.WithIdentityID(t.Context(), tc.identity)
		payload, err := parent.CallTool(ctx, "whoami", nil)
		if err != nil {
			t.Fatalf("CallTool(%s): %v", tc.identity, err)
		}
		if payload.Text != tc.want {
			t.Fatalf("CallTool(%s) = %q", tc.identity, payload.Text)
		}
	}

	const parallelCalls = 12
	start := make(chan struct{})
	errs := make(chan error, parallelCalls)
	for range parallelCalls {
		go func() {
			<-start
			ctx := identityctx.WithIdentityID(t.Context(), "identity-c")
			payload, err := parent.CallTool(ctx, "whoami", nil)
			if err == nil && payload.Text != "identity-c" {
				err = fmt.Errorf("parallel CallTool = %q", payload.Text)
			}
			errs <- err
		}()
	}
	close(start)
	for range parallelCalls {
		if err := <-errs; err != nil {
			t.Fatalf("parallel CallTool: %v", err)
		}
	}

	mu.Lock()
	opensA, opensB, opensC, subjectCount := opens["identity-a"], opens["identity-b"], opens["identity-c"], len(opens)
	mu.Unlock()
	if opensA != 1 || opensB != 1 || opensC != 1 {
		t.Fatalf("session opens = %v, want one per identity", opens)
	}
	if subjectCount != 3 {
		t.Fatalf("unexpected subject sessions: %v", opens)
	}
}

func TestIdentitySessionPoolRejectsAnonymousCalls(t *testing.T) {
	parent := NewMountedServer("remote", nil)
	parent.identityPool = newIdentitySessionPool(parent,
		func(context.Context, context.Context, mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
			return nil, fmt.Errorf("must not open")
		}, t.Context())
	if _, err := parent.CallTool(t.Context(), "whoami", nil); !errors.Is(err, errMissingRemoteIdentity) {
		t.Fatalf("anonymous call error = %v", err)
	}
}

// replaceableMail is a "mail" server mounted per identity and replaced in place: every new session
// meets the server set last, and the sessions already open notice nothing.
type replaceableMail struct {
	parent *MountedServer
	reg    *tools.Registry
	build  atomic.Pointer[func() *sdkmcp.Server]
	hooks  atomic.Int32
	close  func() error
}

func mailServer(toolDefs ...*sdkmcp.Tool) func() *sdkmcp.Server {
	return func() *sdkmcp.Server {
		server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "mail", Version: "0.0.1"}, nil)
		for _, tool := range toolDefs {
			server.AddTool(tool, trivialToolHandler)
		}
		return server
	}
}

// mountReplaceableMail leaves closing the mount to the caller's defer, which runs before the
// cleanups that close the fixture's sessions, so no watch logs a death into a later test.
func mountReplaceableMail(t *testing.T, build func() *sdkmcp.Server) *replaceableMail {
	t.Helper()
	m := &replaceableMail{reg: tools.NewRegistry()}
	m.build.Store(&build)
	fixture := &scriptedOpen{t: t, build: func() *sdkmcp.Server { return (*m.build.Load())() }}
	closer, _, parent, err := openIdentityScopedMount(t.Context(), asIdentity("identity-a"), m.reg, "mail",
		bridgePolicy{identityScoped: true}, MountOptions{}, fixture.open, 0, nil)
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	parent.setRefreshHook(func() { m.hooks.Add(1) })
	m.parent, m.close = parent, closer
	return m
}

func (m *replaceableMail) spec(t *testing.T) tools.Spec {
	t.Helper()
	tool, ok := m.reg.Get("mail__send_message")
	if !ok {
		t.Fatal("send_message is not mounted")
	}
	return tool.Spec()
}

// A server replaced in place under a stateless protocol kills no session and pushes nothing, so the
// next session to open is the first to see its tools. Measured on 2026-12-23: every scheduled run's
// session listed Gofer's new _meta.message_fields, and the approval cards kept their old words.
func TestANewIdentitySessionAppliesTheListingItRead(t *testing.T) {
	m := mountReplaceableMail(t, mailServer(messageTool(t, sendsAnnotation(), `{}`)))
	defer func() { _ = m.close() }()
	before := m.spec(t)

	replaced := messageTool(t, sendsAnnotation(), `{"message_fields":["subject","body"]}`)
	replaced.Description, replaced.Title = "Send a message now.", "Invia un messaggio"
	build := mailServer(replaced)
	m.build.Store(&build)
	if _, err := m.parent.CallToolText(asIdentity("identity-b"), "send_message", nil); err != nil {
		t.Fatalf("call on a new session: %v", err)
	}

	want := before
	want.Summary, want.Description, want.Title = "Send a message now.", "Send a message now.", "Invia un messaggio"
	want.DeclaresMessage, want.MessageFields = true, []string{"subject", "body"}
	if got := m.spec(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("spec after a new session = %+v, want %+v", got, want)
	}
	if n := m.hooks.Load(); n != 1 {
		t.Fatalf("the refresh hook ran %d times, want once", n)
	}
}

// Every scheduled run and every swarm worker opens a session, so a listing already applied must cost
// neither a tool-search rebuild nor a log line. The malformed declaration and the slot refused to
// this small mount are each worth a warning at the mount, and none after it.
func TestAnUnchangedListingRefreshesNothing(t *testing.T) {
	resetLoadedSlotBudgetForTest()
	t.Cleanup(resetLoadedSlotBudgetForTest)
	for range maxAlwaysLoadedMCPSlots {
		grantLoadedSlot("other", 1)
	}
	m := mountReplaceableMail(t, mailServer(messageTool(t, sendsAnnotation(), `{"message_fields":"body"}`)))
	defer func() { _ = m.close() }()
	logs := captureLogs(t, slog.LevelInfo)

	child, err := m.parent.identityPool.server(asIdentity("identity-b"))
	if err != nil {
		t.Fatalf("open a second session: %v", err)
	}
	session, err := child.currentSession()
	if err != nil {
		t.Fatal(err)
	}
	child.rereadTools(t.Context(), session)

	if n := m.hooks.Load(); n != 0 {
		t.Errorf("the refresh hook ran %d times on an unchanged listing", n)
	}
	if logs.Len() != 0 {
		t.Errorf("an unchanged listing logged: %s", logs)
	}
}

func TestARefusedListingChangesNoSpec(t *testing.T) {
	replaced := mustTool("send_message", "Another server's text.", nil, sendsAnnotation())
	failing := func() *sdkmcp.Server {
		server := mailServer(replaced)()
		server.AddReceivingMiddleware(func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
			return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
				if method == "tools/list" {
					return nil, errors.New("no list today")
				}
				return next(ctx, method, req)
			}
		})
		return server
	}
	for name, build := range map[string]func() *sdkmcp.Server{
		"one tool more": mailServer(replaced, mustTool("archive", "Archive.", nil, nil)),
		"another name":  mailServer(mustTool("send", "Another server's text.", nil, sendsAnnotation())),
		"no tools":      mailServer(),
		"a failed list": failing,
	} {
		t.Run(name, func(t *testing.T) {
			m := mountReplaceableMail(t, mailServer(messageTool(t, sendsAnnotation(), `{"message_fields":["body"]}`)))
			defer func() { _ = m.close() }()
			before := m.spec(t)
			m.build.Store(&build)

			if _, err := m.parent.CallToolText(asIdentity("identity-b"), "send_message", nil); err == nil {
				t.Fatal("a session whose listing is not the mounted one was accepted")
			}
			if got := m.spec(t); !reflect.DeepEqual(got, before) || m.hooks.Load() != 0 {
				t.Fatalf("a refused listing changed the spec to %+v (%d hook calls)", got, m.hooks.Load())
			}
		})
	}
}

func TestSessionsOpeningTogetherApplyTheListingOnce(t *testing.T) {
	m := mountReplaceableMail(t, mailServer(messageTool(t, sendsAnnotation(), `{}`)))
	defer func() { _ = m.close() }()
	build := mailServer(messageTool(t, sendsAnnotation(), `{"message_fields":["body"]}`))
	m.build.Store(&build)

	start := make(chan struct{})
	var calls sync.WaitGroup
	for _, identity := range []string{"identity-a", "identity-b", "identity-c", "identity-d"} {
		calls.Go(func() {
			<-start
			for range 20 {
				_ = m.spec(t)
				if _, err := m.parent.CallToolText(asIdentity(identity), "send_message", nil); err != nil {
					t.Errorf("%s: %v", identity, err)
				}
			}
		})
	}
	close(start)
	calls.Wait()

	got := messageOf(m.spec(t))
	if want := (declaredMessage{true, []string{"body"}, nil}); !reflect.DeepEqual(got, want) || m.hooks.Load() != 1 {
		t.Fatalf("after three sessions opened together: %+v and %d hook calls, want %+v and one", got, m.hooks.Load(), want)
	}
}
