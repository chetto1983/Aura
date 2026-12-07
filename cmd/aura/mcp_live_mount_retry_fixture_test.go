package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/obs"
)

// The late mount tests' fixtures: a fake sidecar, a clock the test drives, and the metric reader.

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
	live.ownerContext = ownedByLateOwner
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

// noGrantOwner resolves no owner, as for a server nobody has authorized.
func noGrantOwner(ctx context.Context, _ string, _ mcp.ManagedServer) (context.Context, error) {
	return ctx, nil
}

func ownedByLateOwner(ctx context.Context, _ string, _ mcp.ManagedServer) (context.Context, error) {
	return identityctx.WithIdentityID(ctx, lateOwner), nil
}

// captureLogs sends the default logger to a buffer for the rest of the test; logs reads it.
func captureLogs(t *testing.T) (logs func() string) {
	t.Helper()
	var mu sync.Mutex
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(lockedWriter{mu: &mu, w: &buf}, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return buf.String()
	}
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
