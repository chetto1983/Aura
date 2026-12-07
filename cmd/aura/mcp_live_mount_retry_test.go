package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.uber.org/goleak"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/obs"
)

const lateOwner = "b130c94d-a213-463a-a797-ec124104363a"

func TestLateMountDelaySchedule(t *testing.T) {
	for attempt, want := range map[int]time.Duration{
		0:   30 * time.Second,
		1:   time.Minute,
		2:   2 * time.Minute,
		3:   5 * time.Minute,
		4:   10 * time.Minute,
		5:   30 * time.Minute,
		6:   60 * time.Minute,
		100: 60 * time.Minute,
	} {
		if got := lateMountDelay(attempt); got != want {
			t.Errorf("lateMountDelay(%d) = %v, want %v", attempt, got, want)
		}
	}
}

// A sidecar that was down when Aura started is mounted when it comes up, with no restart:
// the loop tries on the schedule, mounts once, counts it once, and ends.
func TestLateMountMountsWhenTheServerComesUp(t *testing.T) {
	live, sidecar, clock, reader := lateMountFixture(t, 2)

	done := runRetryLate(live, "memory")
	for _, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute} {
		clock.advance(t, want)
	}
	waitDone(t, done, "the loop did not end after the server mounted")

	if !live.Mounted("memory") {
		t.Fatal("the server is not mounted after it came up")
	}
	if got := sidecar.counts(); got != (sidecarCounts{opens: 3}) {
		t.Fatalf("sidecar = %+v, want three opens and nothing closed", got)
	}
	if got := len(live.closers); got != 1 {
		t.Fatalf("closers = %d, want the late mount's one", got)
	}
	if got := lateMountCounts(t, reader); got != 1 {
		t.Fatalf("late_mounted = %d, want 1", got)
	}
	if err := live.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := sidecar.counts().closes; got != 1 {
		t.Fatalf("closes after Close = %d, want the late mount's session closed once", got)
	}
}

// A server the operator disables between two attempts is not tried again.
func TestLateMountStopsWhenTheServerIsDisabled(t *testing.T) {
	live, sidecar, clock, reader := lateMountFixture(t, 1_000)

	done := runRetryLate(live, "memory")
	clock.advance(t, 30*time.Second)
	clock.waitAsleep(t, time.Minute)
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"memory": disabled(lateServer()),
	}}))
	clock.wake(t)
	waitDone(t, done, "the loop went on after the server was disabled")

	if got := sidecar.counts().opens; got != 1 {
		t.Fatalf("opens = %d, want no attempt after the disable", got)
	}
	if got := lateMountCounts(t, reader); got != 0 {
		t.Fatalf("late_mounted = %d, want none", got)
	}
}

// An owner deprovisioned between attempts leaves no grant to mount with; OnAuthorized mounts
// the server when one appears, so the loop ends rather than spending attempts on it.
func TestLateMountStopsWhenTheOwnerIsGone(t *testing.T) {
	live, sidecar, clock, _ := lateMountFixture(t, 0)
	live.ownerContext = func(ctx context.Context, _ string, _ mcp.ManagedServer) context.Context { return ctx }

	done := runRetryLate(live, "memory")
	clock.advance(t, 30*time.Second)
	waitDone(t, done, "the loop went on with no grant owner")

	if got := sidecar.counts().opens; got != 0 {
		t.Fatalf("opens = %d, want no attempt without an owner", got)
	}
}

// An operator's mount and a pending retry leave one mount and one live closer, whichever
// lands first.
func TestLateMountAndMountNowLeaveOneMount(t *testing.T) {
	t.Run("MountNow while the retry sleeps", func(t *testing.T) {
		live, sidecar, clock, reader := lateMountFixture(t, 0)
		done := runRetryLate(live, "memory")
		clock.waitAsleep(t, 30*time.Second)

		live.MountNow(identityctx.WithIdentityID(t.Context(), lateOwner), "memory", lateServer())
		clock.wake(t)
		waitDone(t, done, "the loop went on after the operator's mount")

		if got := sidecar.counts(); got != (sidecarCounts{opens: 1}) {
			t.Fatalf("sidecar = %+v, want the operator's one open and no second session", got)
		}
		if got := lateMountCounts(t, reader); got != 0 {
			t.Fatalf("late_mounted = %d, want none: the operator mounted it", got)
		}
		requireOneLiveMount(t, live, sidecar)
	})

	t.Run("MountNow while the attempt is in flight", func(t *testing.T) {
		live, sidecar, clock, reader := lateMountFixture(t, 0)
		entered, release := sidecar.blockNextOpen()
		done := runRetryLate(live, "memory")
		clock.advance(t, 30*time.Second)
		waitDone(t, entered, "the late attempt never opened the sidecar")

		mounted := make(chan struct{})
		go func() {
			live.MountNow(identityctx.WithIdentityID(context.Background(), lateOwner), "memory", lateServer())
			close(mounted)
		}()
		release()
		waitDone(t, done, "the loop did not end after its attempt mounted")
		waitDone(t, mounted, "the operator's mount never finished")

		if got := sidecar.counts(); got != (sidecarCounts{opens: 2, closes: 1}) {
			t.Fatalf("sidecar = %+v, want the late session replaced by the operator's", got)
		}
		if got := lateMountCounts(t, reader); got != 1 {
			t.Fatalf("late_mounted = %d, want the late attempt's one", got)
		}
		requireOneLiveMount(t, live, sidecar)
	})
}

// A boot failure and a live failure of the same server run one loop, not two.
func TestLateMountRunsOneLoopPerServer(t *testing.T) {
	live, _, clock, _ := lateMountFixture(t, 1_000)
	first := runRetryLate(live, "memory")
	clock.waitAsleep(t, 30*time.Second)

	waitDone(t, runRetryLate(live, "memory"), "a second loop for the same server did not stand down")

	if err := live.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	waitDone(t, first, "Close did not end the first loop")
}

// Close ends a loop asleep on the real clock at once: a 30-minute wait never holds shutdown.
func TestLateMountStopsOnClose(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	seedLateServer(t)
	live := newTestLiveMount()

	live.scheduleLateMount(context.Background(), "memory")
	eventually(t, func() bool { return lateMountRunning(live, "memory") }, "the late mount never started")

	closed := make(chan struct{})
	go func() {
		_ = live.Close()
		close(closed)
	}()
	waitDone(t, closed, "Close waited on a sleeping late mount")
	live.scheduleLateMount(context.Background(), "memory")
	if lateMountRunning(live, "memory") {
		t.Fatal("a late mount started after Close")
	}
}

// The loop belongs to the process: when the process context ends, so does a loop asleep on
// the real clock, with no Close.
func TestLateMountEndsWithTheProcess(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	seedLateServer(t)
	processCtx, endProcess := context.WithCancel(context.Background())
	live := newLiveMount(processCtx, tools.NewRegistry(), &runtimeToolHandles{},
		func(ctx context.Context, _ string, _ mcp.ManagedServer) context.Context { return ctx })
	t.Cleanup(func() { _ = live.Close() })

	done := runRetryLate(live, "memory")
	eventually(t, func() bool { return lateMountRunning(live, "memory") }, "the late mount never started")
	endProcess()
	waitDone(t, done, "the late mount outlived the process")
}

// Serve's boot loop hands each server it could not mount to the late mount; every other
// boot sets no hook and hands nothing.
func TestBootMountFailureIsHandedOver(t *testing.T) {
	withMemoryMCPRegistry(t)
	withLoopbackMCPEgress(t)
	t.Setenv("AURA_MCP_MOUNT_RETRY_ATTEMPTS", "1")
	unreachable := mcp.ManagedServer{
		Type: mcp.ServerTypeStreamableHTTP, URL: "http://127.0.0.1:1/mcp", Env: []string{"MCP_BEARER_TOKEN=fixture"},
		Source: "manual:http", Trust: mcp.ManagedTrust{Class: mcp.TrustRemoteHTTP},
	}
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"bearer": unreachable}}))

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

// seedLateServer puts lateServer in an in-memory registry as "memory", the default-on recipes off.
func seedLateServer(t *testing.T) {
	t.Helper()
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{"memory": lateServer()}}))
}

func lateServer() mcp.ManagedServer {
	return mcp.ManagedServer{
		Type: mcp.ServerTypeStreamableHTTP, URL: "http://127.0.0.1:1/mcp",
		Source: "manual:http", Trust: mcp.ManagedTrust{Class: mcp.TrustRemoteHTTP},
	}
}

func disabled(server mcp.ManagedServer) mcp.ManagedServer {
	off := false
	server.Enabled = &off
	return server
}

// lateMountFixture is a live mounter over a fake sidecar that fails its first `failures`
// opens, a registry holding the server, an owner that resolves, and a clock the test drives.
func lateMountFixture(t *testing.T, failures int) (*liveMCPMount, *fakeSidecar, *lateClock, *sdkmetric.ManualReader) {
	t.Helper()
	seedLateServer(t)
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	sidecar := &fakeSidecar{failures: failures}
	clock := &lateClock{asleep: make(chan time.Duration), wakeUp: make(chan struct{})}
	live := newTestLiveMount()
	live.open = sidecar.open
	live.sleep = clock.sleep
	live.reconnects = mcptools.NewReconnectCounter(provider.Meter("late-mount-test"))
	live.ownerContext = func(ctx context.Context, _ string, _ mcp.ManagedServer) context.Context {
		return identityctx.WithIdentityID(ctx, lateOwner)
	}
	t.Cleanup(func() {
		_ = live.Close()
		_ = provider.Shutdown(context.Background())
	})
	return live, sidecar, clock, reader
}

// lateMountRunning reports whether a late loop holds name.
func lateMountRunning(live *liveMCPMount, name string) bool {
	live.mu.Lock()
	defer live.mu.Unlock()
	_, running := live.retrying[name]
	return running
}

// eventually polls cond until it holds or five seconds pass.
func eventually(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal(msg)
		}
		time.Sleep(time.Millisecond)
	}
}

func runRetryLate(live *liveMCPMount, name string) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		live.retryLate(context.Background(), name)
	}()
	return done
}

func waitDone(t *testing.T, done <-chan struct{}, msg string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal(msg)
	}
}

func requireOneLiveMount(t *testing.T, live *liveMCPMount, sidecar *fakeSidecar) {
	t.Helper()
	if !live.Mounted("memory") {
		t.Fatal("the server is not mounted")
	}
	if got := len(live.closers); got != 1 {
		t.Fatalf("closers = %d, want one", got)
	}
	if err := live.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := sidecar.counts(); got.opens-got.closes != 0 {
		t.Fatalf("sidecar = %+v after Close, want every session closed exactly once", got)
	}
}

func lateMountCounts(t *testing.T, reader *sdkmetric.ManualReader) int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect: %v", err)
	}
	var total int64
	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != obs.MustDescriptor(obs.MCPReconnectsID).Name {
				continue
			}
			for _, p := range m.Data.(metricdata.Sum[int64]).DataPoints {
				server, _ := p.Attributes.Value(attribute.Key(obs.AttributeServer))
				outcome, _ := p.Attributes.Value(attribute.Key(obs.AttributeOutcome))
				if server.AsString() != "memory" || outcome.AsString() != mcptools.ReconnectLateMounted {
					t.Fatalf("counted server=%q outcome=%q, want memory late_mounted only", server.AsString(), outcome.AsString())
				}
				total += p.Value
			}
		}
	}
	return total
}

// lateClock hands each sleep to the test: asleep reports the delay asked for, wakeUp ends it.
type lateClock struct {
	asleep chan time.Duration
	wakeUp chan struct{}
}

func (c *lateClock) sleep(ctx context.Context, d time.Duration) error {
	select {
	case c.asleep <- d:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-c.wakeUp:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *lateClock) waitAsleep(t *testing.T, want time.Duration) {
	t.Helper()
	select {
	case got := <-c.asleep:
		if got != want {
			t.Fatalf("slept %v, want %v", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the loop never slept %v", want)
	}
}

func (c *lateClock) wake(t *testing.T) {
	t.Helper()
	select {
	case c.wakeUp <- struct{}{}:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop was not asleep")
	}
}

func (c *lateClock) advance(t *testing.T, want time.Duration) {
	t.Helper()
	c.waitAsleep(t, want)
	c.wake(t)
}

type sidecarCounts struct{ opens, closes int }

// fakeSidecar stands in for mcptools.MountManagedServerWithOptions: it registers one tool
// per successful open, as the bridge does, and counts opens and closes. Register panics on a
// duplicate, so two sessions of one server mounted at once fail the test.
type fakeSidecar struct {
	failures int

	mu        sync.Mutex
	n         sidecarCounts
	blockNext func()
}

func (f *fakeSidecar) open(_, _ context.Context, reg *tools.Registry, name string, _ mcp.ManagedServer, _ mcptools.MountOptions) (func() error, []string, *mcptools.MountedServer, error) {
	f.mu.Lock()
	f.n.opens++
	opens, wait := f.n.opens, f.blockNext
	f.blockNext = nil
	f.mu.Unlock()
	if wait != nil {
		wait()
	}
	if opens <= f.failures {
		return nil, nil, nil, fmt.Errorf("%w: connection refused", mcp.ErrTransport)
	}
	tool := name + "__probe"
	reg.Register(probeTool{name: tool})
	return func() error {
		f.mu.Lock()
		f.n.closes++
		f.mu.Unlock()
		return nil
	}, []string{tool}, nil, nil
}

// blockNextOpen holds the next open until release; entered closes once that open has begun.
func (f *fakeSidecar) blockNextOpen() (entered <-chan struct{}, release func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	began, gate := make(chan struct{}), make(chan struct{})
	f.blockNext = func() {
		close(began)
		<-gate
	}
	return began, func() { close(gate) }
}

func (f *fakeSidecar) counts() sidecarCounts {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n
}

type probeTool struct{ name string }

func (p probeTool) Spec() tools.Spec { return tools.Spec{Name: p.name} }

func (probeTool) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	return tools.ToolResult{}, nil
}
