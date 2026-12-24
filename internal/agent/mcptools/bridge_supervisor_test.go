package mcptools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

// attachedMountedServer builds a MountedServer with an initial session over a
// fixture built by build(), wired for redial through a scriptedOpen. The initial
// connect deliberately bypasses the fixture's dial counter/error script — those
// track REDIAL attempts only, so a test asserting "exactly N redial dials" isn't
// off by one from the initial connect.
func attachedMountedServer(t *testing.T, build func() *sdkmcp.Server, errs ...error) (*MountedServer, *scriptedOpen) {
	t.Helper()
	fixture := &scriptedOpen{t: t, build: build, errs: errs}
	srv := NewMountedServer("fixture", fixture.open)

	server := build()
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	ctx := context.Background()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("initial server.Connect: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	session, err := connectClient(ctx, clientTransport, mcp.SessionOptions{ToolListChanged: srv.onToolListChanged})
	if err != nil {
		t.Fatalf("initial client.Connect: %v", err)
	}
	attachForTest(t, srv, session)
	return srv, fixture
}

func TestMountedServer_CallToolText_Success(t *testing.T) {
	srv, _ := newInMemoryMounted(t, sandboxTools()...)
	text, err := srv.CallToolText(context.Background(), "sandbox_exec", map[string]any{"container_id": "abc"})
	if err != nil {
		t.Fatalf("CallToolText: %v", err)
	}
	if !strings.HasPrefix(text, "sandbox_exec:") {
		t.Fatalf("text = %q, want routed to sandbox_exec", text)
	}
}

// TestMountedServer_CallToolText_ToolErrorIsTyped covers the domain-outcome
// chain's single call site: a tool reporting isError=true surfaces as a
// *mcp.ToolCallError, matched by errors.As exactly as llm_agent_retry.go does.
func TestMountedServer_CallToolText_ToolErrorIsTyped(t *testing.T) {
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fixture", Version: "0.0.1"}, nil)
	server.AddTool(mustTool("fail", "Always fails.", nil, nil), func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		return &sdkmcp.CallToolResult{IsError: true, Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "boom"}}}, nil
	})
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	ctx := context.Background()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	srv := NewMountedServer("fixture", nil)
	session, err := connectClient(ctx, clientTransport, mcpSessionOptionsFor(srv))
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	attachForTest(t, srv, session)

	_, callErr := srv.CallToolText(ctx, "fail", nil)
	if _, ok := errors.AsType[*mcp.ToolCallError](callErr); !ok {
		t.Fatalf("CallToolText error = %v, want *mcp.ToolCallError", callErr)
	}
}

// TestMountedServer_DeathObservedWithoutCall proves the property bridge_ping.go
// existed to provide: a dead server is noticed by Wait(), not by making a call
// first.
func TestMountedServer_DeathObservedWithoutCall(t *testing.T) {
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fixture", Version: "0.0.1"}, nil)
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	ctx := context.Background()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect: %v", err)
	}
	srv := NewMountedServer("fixture", nil)
	session, err := connectClient(ctx, clientTransport, mcpSessionOptionsFor(srv))
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	attachForTest(t, srv, session)

	if srv.isDead() {
		t.Fatal("precondition: server must not already be dead")
	}
	if err := serverSession.Close(); err != nil {
		t.Fatalf("close server session: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if srv.isDead() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("watch() never observed the peer's death — no tool call was made")
}

// TestMountedServer_ReadOnlyRedialsAndReissues covers the redial-then-reissue
// path for a read-only tool: the next call after death succeeds against a
// restarted peer.
func TestMountedServer_ReadOnlyRedialsAndReissues(t *testing.T) {
	srv, fixture := attachedMountedServer(t, readOnlyLookupServer)
	bridged := bridgeTools("catalog", srv, []*sdkmcp.Tool{
		mustTool("lookup", "Look something up.", nil, &sdkmcp.ToolAnnotations{ReadOnlyHint: true}),
	}, time.Second)
	srv.trackBridgedTools(bridged)

	// Kill the live session's underlying connection directly (not through the
	// fixture) so the FIRST CallToolText observes the transport failure itself.
	killLiveSession(t, srv)

	text, err := srv.CallToolText(context.Background(), "lookup", map[string]any{"query": "x"})
	if err != nil {
		t.Fatalf("CallToolText after redial: %v", err)
	}
	if !strings.HasPrefix(text, "lookup:") {
		t.Fatalf("text = %q, want served by the redialed session", text)
	}
	if fixture.dialCount() != 1 {
		t.Fatalf("want exactly 1 redial dial, got %d", fixture.dialCount())
	}
}

// A sidecar updated in place comes back as a new session and sends no tools/list_changed, so the
// redial is the only moment its new descriptions can be read. Measured on 2026-11-23: the PIM's
// send_email began to require accountId, and the model kept reading the old "omit it" text.
func TestMountedServer_RedialRereadsTheToolDescriptions(t *testing.T) {
	var builds atomic.Int32
	build := func() *sdkmcp.Server {
		description := "Old description."
		if builds.Add(1) > 1 {
			description = "New description."
		}
		server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fixture", Version: "0.0.1"}, nil)
		server.AddTool(mustTool("lookup", description, nil, &sdkmcp.ToolAnnotations{ReadOnlyHint: true}), trivialToolHandler)
		return server
	}
	srv, _ := attachedMountedServer(t, build)
	advertised, err := advertisedTools(context.Background(), srv)
	if err != nil {
		t.Fatalf("advertisedTools: %v", err)
	}
	srv.trackAcceptedTools(advertised)
	bridged := bridgeTools("catalog", srv, advertised, time.Second)
	srv.trackBridgedTools(bridged)

	killLiveSession(t, srv)
	if _, err := srv.CallToolText(context.Background(), "lookup", map[string]any{"query": "x"}); err != nil {
		t.Fatalf("CallToolText after redial: %v", err)
	}

	if got := bridged[0].Spec().Description; !strings.Contains(got, "New description.") {
		t.Fatalf("description after redial = %q, want the restarted server's", got)
	}
}

// killLiveSession closes the CURRENT session's underlying connection from
// outside MountedServer's own bookkeeping, simulating a peer that vanished
// mid-run without MountedServer having initiated the close.
func killLiveSession(t *testing.T, srv *MountedServer) {
	t.Helper()
	session, err := srv.currentSession()
	if err != nil {
		t.Fatalf("currentSession: %v", err)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("kill session: %v", err)
	}
}

// dropsConnectionOnSend serves a mutating "send" whose handler drops the connection before it
// answers: the call provably reached the peer and its transport then failed, which is the one
// case the no-replay policy exists for. Killing the session before the call cannot stand in
// for it, because watch() may or may not have seen that death by the time the call starts.
//
// go-sdk v1.8.0's ServerSession.Close waits for in-flight handlers, this one included, and
// cancels only subscriptions/listen requests (mcp/server.go Close, internal/jsonrpc2/conn.go
// Close). So the handler starts Close from outside itself, pings the client until a ping is
// refused (Call refuses as soon as Close has marked the connection closing), and only then
// returns. Its answer is then written on a closing connection: the write fails, breaks the
// connection and cancels anything else in flight (conn.go write), and the client reads EOF.
//
// The version before waited on its own ctx and was freed only if Close cancelled the client's
// subscriptions/listen first. Under the coverage gate's load it once took its snapshot of
// listenIDs before the listen handler had registered, and the call hung for ten minutes.
func dropsConnectionOnSend() *sdkmcp.Server {
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fixture", Version: "0.0.1"}, nil)
	server.AddTool(mustTool("send", "Send.", nil, nil), func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		go func() { _ = req.Session.Close() }()
		for req.Session.Ping(ctx, &sdkmcp.PingParams{}) == nil {
		}
		return nil, errors.New("connection dropped before the answer")
	})
	return server
}

// The fixture's drop must not lean on the client's subscriptions/listen stream: a client that
// opens none still sees the transport fail, and promptly. With the version before, this call
// waited out its deadline every time.
func TestDropsConnectionOnSendDropsWithoutAListenStream(t *testing.T) {
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := dropsConnectionOnSend().Connect(context.Background(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	session, err := connectClient(context.Background(), clientTransport, mcp.SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "send", Arguments: map[string]any{"x": "y"}})
	if err == nil || ctx.Err() != nil || !strings.Contains(err.Error(), "EOF") {
		t.Fatalf("call = %v (deadline: %v), want the transport's EOF before the deadline", err, ctx.Err())
	}
}

// TestMountedServer_MutatingNotReplayedAfterDeath covers the no-replay
// guarantee: a mutating tool whose transport failed after send redials but does
// NOT reissue.
func TestMountedServer_MutatingNotReplayedAfterDeath(t *testing.T) {
	srv, fixture := attachedMountedServer(t, dropsConnectionOnSend)
	bridged := bridgeTools("mail", srv, []*sdkmcp.Tool{mustTool("send", "Send.", nil, nil)}, time.Second)
	srv.trackBridgedTools(bridged)

	_, err := srv.CallToolText(context.Background(), "send", map[string]any{"x": "y"})
	if err == nil || !mcp.IsTransportError(err) || !strings.Contains(err.Error(), "reconnected but not replayed") {
		t.Fatalf("error = %v, want the reconnected-but-not-replayed transport error", err)
	}
	if fixture.dialCount() != 1 {
		t.Fatalf("want exactly 1 redial dial, got %d", fixture.dialCount())
	}
}

// TestMountedServer_MutatingCallOnAKnownDeadSessionIsSentOnce covers the other side: a session
// watch() already saw die never carried the call, so the redialed session sends it, once. This
// is the first action after a sandbox box was suspended for idleness.
func TestMountedServer_MutatingCallOnAKnownDeadSessionIsSentOnce(t *testing.T) {
	var sends atomic.Int32
	build := func() *sdkmcp.Server {
		server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fixture", Version: "0.0.1"}, nil)
		server.AddTool(mustTool("send", "Send.", nil, nil), func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			sends.Add(1)
			return trivialToolHandler(ctx, req)
		})
		return server
	}
	srv, fixture := attachedMountedServer(t, build)
	bridged := bridgeTools("mail", srv, []*sdkmcp.Tool{mustTool("send", "Send.", nil, nil)}, time.Second)
	srv.trackBridgedTools(bridged)

	killLiveSession(t, srv)
	waitUntilDead(t, srv)

	text, err := srv.CallToolText(context.Background(), "send", map[string]any{"x": "y"})
	if err != nil || !strings.HasPrefix(text, "send:") {
		t.Fatalf("call on a known-dead session = %q, %v; want it sent on the redialed one", text, err)
	}
	if fixture.dialCount() != 1 || sends.Load() != 1 {
		t.Fatalf("dials = %d, sends = %d; want one redial and exactly one send", fixture.dialCount(), sends.Load())
	}
}

// Only a failure before the call's first send says that nothing was sent. The words stay those of
// the failure, which the model reads.
func TestMountedServer_AFailureBeforeTheFirstSendSaysSo(t *testing.T) {
	failOpen := errors.New("dial refused")
	pooled := func(connect openSessionFunc) *MountedServer {
		srv := NewMountedServer("remote", nil)
		srv.identityPool = newIdentitySessionPool(srv, connect, t.Context())
		return srv
	}
	for name, tc := range map[string]struct {
		server  func(*testing.T) *MountedServer
		says    string
		notSent bool
	}{
		"no session yet": {func(*testing.T) *MountedServer { return NewMountedServer("remote", nil) }, "has no session", true},
		"the pool cannot open one": {func(*testing.T) *MountedServer {
			return pooled(func(context.Context, context.Context, mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
				return nil, failOpen
			})
		}, "dial refused", true},
		"the pool is closed": {func(t *testing.T) *MountedServer {
			srv := pooled(nil)
			if err := srv.Close(); err != nil {
				t.Fatal(err)
			}
			return srv
		}, "pool is closed", true},
		"the redial failed": {func(t *testing.T) *MountedServer {
			srv, _ := attachedMountedServer(t, readOnlyLookupServer, failOpen)
			killLiveSession(t, srv)
			waitUntilDead(t, srv)
			return srv
		}, "dial refused", true},
		"lost after the send": {func(t *testing.T) *MountedServer {
			srv, _ := attachedMountedServer(t, dropsConnectionOnSend)
			return srv
		}, "not replayed", false},
		"lost after the send, and the redial failed": {func(t *testing.T) *MountedServer {
			srv, _ := attachedMountedServer(t, dropsConnectionOnSend, failOpen)
			return srv
		}, "dial refused", false},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := identityctx.WithIdentityID(t.Context(), identityctx.LocalOperatorIdentity)
			_, err := tc.server(t).CallTool(ctx, "send", nil)
			if err == nil || errors.Is(err, mcp.ErrNotSent) != tc.notSent || !strings.Contains(err.Error(), tc.says) ||
				strings.Contains(err.Error(), mcp.ErrNotSent.Error()) {
				t.Fatalf("error = %v (not sent: %v), want %q and not sent %v", err, errors.Is(err, mcp.ErrNotSent), tc.says, tc.notSent)
			}
		})
	}
}

func waitUntilDead(t *testing.T, srv *MountedServer) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !srv.isDead() {
		if time.Now().After(deadline) {
			t.Fatal("watch() never recorded the session's death")
		}
		time.Sleep(time.Millisecond)
	}
}

// TestMountedServer_IdempotencyScopedOperationNeverRedials covers the strongest
// no-replay signal: an idempotency operation scoped ScopeMCPTool must not
// redial-and-retry at all — byte-identical semantics to bridge_reconnect.go's
// equivalent guard.
func TestMountedServer_IdempotencyScopedOperationNeverRedials(t *testing.T) {
	srv, fixture := attachedMountedServer(t, dropsConnectionOnSend)
	t.Cleanup(func() { _ = srv.Close() }) // no redial replaces the dead session, so close it here

	op := idempotency.Operation{
		Key:         idempotency.OperationKey{IdentityID: identityctx.LocalOperatorIdentity, Scope: idempotency.ScopeMCPTool, Key: "mcp-mutation"},
		Fingerprint: [32]byte{1},
	}
	ctx, err := idempotency.WithOperation(identityctx.WithIdentityID(context.Background(), identityctx.LocalOperatorIdentity), op)
	if err != nil {
		t.Fatal(err)
	}

	_, callErr := srv.CallToolText(ctx, "send", map[string]any{"message": "hello"})
	if callErr == nil || !mcp.IsTransportError(callErr) || !strings.Contains(callErr.Error(), "not replayed or reconnected") {
		t.Fatalf("error = %v, want the not-replayed-or-reconnected transport error", callErr)
	}
	if fixture.dialCount() != 0 {
		t.Fatalf("an idempotency-scoped mutation must never redial, got %d dials", fixture.dialCount())
	}
}

// TestMountedServer_RedialBreakerOpensAfterThreeFailures pins the exact error
// text and the fact that a 4th attempt during the cooldown never dials at all.
func TestMountedServer_RedialBreakerOpensAfterThreeFailures(t *testing.T) {
	buildReadOnly := readOnlyLookupServer
	failOpen := errors.New("dial refused")
	srv, fixture := attachedMountedServer(t, buildReadOnly, failOpen, failOpen, failOpen)
	bridged := bridgeTools("catalog", srv, []*sdkmcp.Tool{
		mustTool("lookup", "Look something up.", nil, &sdkmcp.ToolAnnotations{ReadOnlyHint: true}),
	}, time.Second)
	srv.trackBridgedTools(bridged)

	killLiveSession(t, srv)
	for i := range mcpRedialBreakerAfter {
		if _, err := srv.CallToolText(context.Background(), "lookup", nil); !errors.Is(err, failOpen) {
			t.Fatalf("failure %d: want the scripted dial error to surface, got %v", i+1, err)
		}
		// Clear the backoff delay set after each failure so the next attempt hits
		// the redial path immediately instead of waiting out the schedule — the
		// breaker THRESHOLD, not the backoff SCHEDULE, is what this test pins.
		srv.mu.Lock()
		srv.nextRedialAfter = time.Time{}
		srv.mu.Unlock()
	}

	_, err := srv.CallToolText(context.Background(), "lookup", nil)
	if !mcp.IsTransportError(err) || !strings.Contains(err.Error(), "breaker open") {
		t.Fatalf("post-threshold call should fail fast with breaker-open error, got %v", err)
	}
	if got := fixture.dialCount(); got != mcpRedialBreakerAfter {
		t.Fatalf("breaker-open call must not attempt a dial, dials=%d want %d", got, mcpRedialBreakerAfter)
	}
}

// TestMountedServer_ToolSetDriftMarksDeadSticky covers D-104: a server-pushed
// tools/list_changed whose name SET differs from the set accepted at mount marks
// the server dead with the shared error text, and the failure is sticky — a
// later successful re-list does not clear it.
func TestMountedServer_ToolSetDriftMarksDeadSticky(t *testing.T) {
	srv, server := newInMemoryMounted(t, mustTool("send", "Send.", nil, nil))
	advertised, err := advertisedTools(context.Background(), srv)
	if err != nil {
		t.Fatalf("advertisedTools: %v", err)
	}
	srv.trackAcceptedTools(advertised)

	server.AddTool(mustTool("archive", "Archive.", nil, nil), trivialToolHandler)

	waitFor(t, func() bool {
		_, err := srv.currentSession()
		return err != nil && strings.Contains(err.Error(), "tool set changed; restart required")
	}, "tool-set drift was never observed")

	// Sticky: removing the added tool again (restoring the ORIGINAL set) must
	// NOT clear the drift error — the server already told a different story once.
	server.RemoveTools("archive")
	time.Sleep(20 * time.Millisecond)
	if _, err := srv.currentSession(); err == nil || !strings.Contains(err.Error(), "restart required") {
		t.Fatalf("drift error was cleared by a later re-list, got %v", err)
	}
}

// TestMountedServer_RefreshInPlaceOnSameNameSet covers the OTHER branch: a
// same-name-set push (description/schema only) refreshes the bridgedTool's
// stored spec in place and fires the refresh hook; the registry is never
// touched (there is no registry in this test at all — proving the point).
func TestMountedServer_RefreshInPlaceOnSameNameSet(t *testing.T) {
	srv, server := newInMemoryMounted(t, mustTool("send", "Old description.", nil, nil))
	advertised, err := advertisedTools(context.Background(), srv)
	if err != nil {
		t.Fatalf("advertisedTools: %v", err)
	}
	srv.trackAcceptedTools(advertised)
	bridged := bridgeTools("mail", srv, advertised, time.Second)
	srv.trackBridgedTools(bridged)

	var hookCalls int
	var mu sync.Mutex
	srv.setRefreshHook(func() {
		mu.Lock()
		hookCalls++
		mu.Unlock()
	})

	server.AddTool(mustTool("send", "New description.", nil, nil), trivialToolHandler)

	waitFor(t, func() bool {
		return strings.Contains(bridged[0].Spec().Description, "New description.")
	}, "in-place refresh never observed the new description")
	// The notification goroutine stores the spec before it fires the hook, so the new
	// description can show while the hook is still to come: wait for it, do not sample it.
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return hookCalls > 0
	}, "refresh hook must fire on an in-place spec change")
	if _, err := srv.currentSession(); err != nil {
		t.Fatalf("a same-name-set change must not mark the server dead, got %v", err)
	}
}

// TestMountedServer_CloseIsIdempotent covers Close's idempotent contract across
// repeated calls; TestMain's goleak.VerifyTestMain independently catches any
// leaked watch() goroutine at suite end.
func TestMountedServer_CloseIsIdempotent(t *testing.T) {
	srv, _ := newInMemoryMounted(t, sandboxTools()...)
	for range 3 {
		if err := srv.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}
}

// TestMountedServer_ConcurrentCallsSingleFlightRedial covers single-flight: 8
// concurrent CallToolText calls racing the SAME dead session collapse onto one
// dial attempt.
func TestMountedServer_ConcurrentCallsSingleFlightRedial(t *testing.T) {
	srv, fixture := attachedMountedServer(t, readOnlyLookupServer)
	bridged := bridgeTools("catalog", srv, []*sdkmcp.Tool{
		mustTool("lookup", "Look something up.", nil, &sdkmcp.ToolAnnotations{ReadOnlyHint: true}),
	}, time.Second)
	srv.trackBridgedTools(bridged)
	killLiveSession(t, srv)

	const callers = 8
	errs := make(chan error, callers)
	for range callers {
		go func() {
			_, err := srv.CallToolText(context.Background(), "lookup", nil)
			errs <- err
		}()
	}
	for range callers {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent CallToolText: %v", err)
		}
	}
	if got := fixture.dialCount(); got != 1 {
		t.Fatalf("concurrent transport failures should single-flight one dial, got %d", got)
	}
}

func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestRedialBackoff_Schedule(t *testing.T) {
	cases := []struct {
		failures int
		want     time.Duration
	}{
		{-1, 0},
		{0, 0},
		{1, mcpRedialBackoffMin},
		{2, 1 * time.Second},
		{3, 2 * time.Second},
		{7, mcpRedialBackoffMax},
		{50, mcpRedialBackoffMax},
	}
	for _, c := range cases {
		if got := redialBackoff(c.failures); got != c.want {
			t.Errorf("redialBackoff(%d) = %v, want %v", c.failures, got, c.want)
		}
	}
}

// TestIsSessionTransportFailure table-tests the classifier directly, per the
// plan's own requirement — a misclassification here either replays a mutation
// or fails to retry a transient boot race.
func TestIsSessionTransportFailure(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"context canceled excluded", context.Canceled, false},
		{"wrapped context canceled excluded", fmt.Errorf("call: %w", context.Canceled), false},
		{"io.EOF", io.EOF, true},
		{"io.ErrUnexpectedEOF", io.ErrUnexpectedEOF, true},
		{"io.ErrClosedPipe", io.ErrClosedPipe, true},
		{"net.ErrClosed", net.ErrClosed, true},
		{"unrelated error", errors.New("tool says no"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isSessionTransportFailure(c.err); got != c.want {
				t.Errorf("isSessionTransportFailure(%v) = %v, want %v", c.err, got, c.want)
			}
		})
	}
}

// A fixture's mount must be closed once its test ends. Closing only the session left
// the death-watch to mark the mount dead and log "mcp session closed" after the test,
// into whatever slog default a later test had installed: the race detector caught
// that write against a log-asserting test's captured buffer on 2026-11-12. A closed
// mount's watch logs nothing.
func TestAMountedFixtureIsClosedWhenItsTestEnds(t *testing.T) {
	var srv *MountedServer
	t.Run("fixture", func(t *testing.T) { srv, _ = newInMemoryMounted(t) })
	srv.mu.Lock()
	closed := srv.closed
	srv.mu.Unlock()
	if !closed {
		t.Fatal("the fixture's mount is still open after its test ended, so its watch can log into a later test")
	}
}
