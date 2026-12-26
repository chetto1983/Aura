package usersandbox

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
)

// chromeBackend answers the Chrome probe with chrome's state and records suspends; the router's
// stop timers call it from their own goroutines.
type chromeBackend struct {
	fakeBackend
	mu        sync.Mutex
	chrome    bool
	execErr   error
	probes    int
	onProbe   func()
	stopErr   error
	stops     []BoxHandle
	running   []BoxHandle
	resolveMu sync.Mutex
}

func (b *chromeBackend) Resolve(ctx context.Context, spec SandboxSpec) (BoxHandle, error) {
	b.resolveMu.Lock()
	defer b.resolveMu.Unlock()
	return b.fakeBackend.Resolve(ctx, spec)
}

func (b *chromeBackend) Exec(_ context.Context, _ BoxHandle, req ExecRequest) (ExecResult, error) {
	if req.Command != chromeProbe {
		return ExecResult{}, nil
	}
	b.mu.Lock()
	hook := b.onProbe
	b.onProbe = nil
	b.mu.Unlock()
	if hook != nil {
		hook()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.probes++
	if b.execErr != nil {
		return ExecResult{}, b.execErr
	}
	if b.chrome {
		return ExecResult{ExitCode: 0}, nil
	}
	return ExecResult{ExitCode: 1}, nil
}

func (b *chromeBackend) Suspend(_ context.Context, h BoxHandle) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopErr != nil {
		return b.stopErr
	}
	b.stops = append(b.stops, h)
	return nil
}

func (b *chromeBackend) RunningBrowserBoxes(context.Context) ([]BoxHandle, error) {
	return b.running, nil
}

func (b *chromeBackend) set(chrome bool, execErr error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.chrome, b.execErr = chrome, execErr
}

func (b *chromeBackend) state() (stops []BoxHandle, probes int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]BoxHandle(nil), b.stops...), b.probes
}

func newChromeRouter(t *testing.T) (*SandboxRouter, *chromeBackend, context.Context) {
	t.Helper()
	b := &chromeBackend{}
	b.t = t
	r := NewSandboxRouter(b, unitSandboxConfig())
	r.browserIdleAfter = 30 * time.Millisecond
	return r, b, identityctx.WithIdentityID(context.Background(), "a")
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (r *SandboxRouter) watching(identityID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.browserWatch[identityID]
	return ok
}

func TestABrowserBoxStopsOnceItsChromeHasClosed(t *testing.T) {
	r, b, ctx := newChromeRouter(t)
	if _, err := r.RouteBrowser(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the stop", func() bool { stops, _ := b.state(); return len(stops) == 1 })
	stops, _ := b.state()
	if stops[0].Kind != Browser || stops[0].IdentityID != "a" {
		t.Fatalf("stopped %+v, want a's browser box", stops[0])
	}
	waitFor(t, "the watch to end", func() bool { return !r.watching("a") })
	r.mu.Lock()
	_, held := r.handles[trackingKey("a", Browser)]
	r.mu.Unlock()
	if held {
		t.Fatal("the router still holds the stopped box")
	}
	if _, err := r.RouteBrowser(ctx); err != nil || !r.watching("a") {
		t.Fatalf("a browser call after the stop: %v, watching %v; want the box routed and watched again", err, r.watching("a"))
	}
}

func TestABrowserBoxWithItsChromeOpenWaits(t *testing.T) {
	r, b, ctx := newChromeRouter(t)
	b.set(true, nil)
	if _, err := r.RouteBrowser(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "three looks", func() bool { _, probes := b.state(); return probes >= 3 })
	if stops, _ := b.state(); len(stops) != 0 {
		t.Fatalf("stopped %+v with its Chrome open", stops)
	}
	b.set(false, nil)
	waitFor(t, "the stop after Chrome closed", func() bool { stops, _ := b.state(); return len(stops) == 1 })
}

func TestABrowserCallPushesTheStopBack(t *testing.T) {
	r, b, ctx := newChromeRouter(t)
	if _, err := r.RouteBrowser(ctx); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		r.TouchBrowser("a")
		time.Sleep(10 * time.Millisecond)
	}
	if stops, probes := b.state(); len(stops) != 0 || probes != 0 {
		t.Fatalf("stops %d and probes %d while calls kept coming", len(stops), probes)
	}
	waitFor(t, "the stop after the calls", func() bool { stops, _ := b.state(); return len(stops) == 1 })
}

func TestABrowserBoxThatCannotBeLookedIntoIsLeftRunning(t *testing.T) {
	r, b, ctx := newChromeRouter(t)
	b.set(false, errors.New("exec refused"))
	if _, err := r.RouteBrowser(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the watch to end", func() bool { return !r.watching("a") })
	if stops, probes := b.state(); len(stops) != 0 || probes != 1 {
		t.Fatalf("stops %d probes %d, want one failed look and no stop", len(stops), probes)
	}
}

func TestACallDuringTheLookKeepsItsBox(t *testing.T) {
	r, b, ctx := newChromeRouter(t)
	b.mu.Lock()
	b.onProbe = func() { r.TouchBrowser("a") }
	b.mu.Unlock()
	if _, err := r.RouteBrowser(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the stop after the second look", func() bool { stops, _ := b.state(); return len(stops) == 1 })
	if _, probes := b.state(); probes != 2 {
		t.Fatalf("the box stopped after %d looks, want 2: the call during the first look kept it", probes)
	}
}

func TestABrowserBoxWhoseStopFailsIsResolvedAgainOnItsNextCall(t *testing.T) {
	r, b, ctx := newChromeRouter(t)
	b.stopErr = errors.New("container stop timed out")
	if _, err := r.RouteBrowser(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the watch to end", func() bool { return !r.watching("a") })
	r.mu.Lock()
	_, held := r.handles[trackingKey("a", Browser)]
	r.mu.Unlock()
	if !held {
		t.Fatal("a box whose stop failed was dropped by the router")
	}
	r.TouchBrowser("a")
	if !r.watching("a") {
		t.Fatal("a call over the open MCP session left the box unwatched")
	}
	r.mu.Lock()
	r.forgetBrowser("a")
	r.mu.Unlock()
	before := len(b.resolved)
	if _, err := r.RouteBrowser(ctx); err != nil || len(b.resolved) != before+1 || !r.watching("a") {
		t.Fatalf("next call: %v, resolved %d more; want the box resolved again, which relaunches its egress, and watched", err, len(b.resolved)-before)
	}
}

func (b *chromeBackend) PurgeBrowserCredentials(context.Context, string) error { return nil }

func TestTeardownStopsTheBrowserTimer(t *testing.T) {
	for name, teardown := range map[string]func(*SandboxRouter, context.Context) error{
		"destroy": func(r *SandboxRouter, ctx context.Context) error { return r.Destroy(ctx, "a") },
		"purge":   func(r *SandboxRouter, ctx context.Context) error { return r.PurgeBrowserCredentials(ctx, "a") },
	} {
		r, b, ctx := newChromeRouter(t)
		r.browserIdleAfter = time.Hour
		if _, err := r.RouteBrowser(ctx); err != nil {
			t.Fatal(err)
		}
		if err := teardown(r, ctx); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if r.watching("a") {
			t.Fatalf("%s left the browser box's timer armed", name)
		}
		if _, probes := b.state(); probes != 0 {
			t.Fatalf("%s: probes = %d, want 0", name, probes)
		}
	}
}

func TestBootWatchesTheRunningBrowserBoxesAndStartsNone(t *testing.T) {
	r, b, _ := newChromeRouter(t)
	b.running = []BoxHandle{{ContainerID: "c1", IdentityID: "x", Kind: Browser}, {ContainerID: "c2", IdentityID: "y", Kind: Browser}}
	watched, err := r.WatchBrowserBoxes(context.Background())
	if err != nil || watched != 2 {
		t.Fatalf("WatchBrowserBoxes = %d, %v; want 2", watched, err)
	}
	if len(b.resolved) != 0 {
		t.Fatalf("boot resolved %d boxes, want none started", len(b.resolved))
	}
	waitFor(t, "both stops", func() bool { stops, _ := b.state(); return len(stops) == 2 })
	if _, err := (&SandboxRouter{}).WatchBrowserBoxes(context.Background()); err == nil {
		t.Fatal("a router without a backend watched browser boxes")
	}
	if watched, err := NewSandboxRouter(&fakeBackend{t: t}, unitSandboxConfig()).WatchBrowserBoxes(context.Background()); watched != 0 || err != nil {
		t.Fatalf("a backend that lists no browser boxes: %d, %v; want 0, nil", watched, err)
	}
}

// The idle reaper still takes only the shell box: a browser box is stopped by its own timer.
func TestTheReaperLeavesTheBrowserBoxToItsTimer(t *testing.T) {
	b := &fakeBackend{t: t}
	r := NewSandboxRouter(b, unitSandboxConfig())
	r.browserIdleAfter = time.Hour
	now := time.Now()
	r.now = func() time.Time { return now }
	ctx := identityctx.WithIdentityID(context.Background(), "a")
	if _, err := r.Route(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RouteBrowser(ctx); err != nil {
		t.Fatal(err)
	}
	n, err := r.SuspendIdle(ctx, now.Add(30*24*time.Hour))
	if err != nil || n != 1 || len(b.suspended) != 1 || b.suspended[0].Kind != Shell {
		t.Fatalf("SuspendIdle = %d, %v, suspended %+v; want the shell box alone", n, err, b.suspended)
	}
}

// Boot watches only running boxes: a stopped one has nothing to stop.
func TestDockerBackendListsTheRunningBrowserBoxes(t *testing.T) {
	cli := newFakeDockerClient(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Query().Get("all") == "1" {
			return dockerJSONResponse(http.StatusInternalServerError, `{"message":"listed stopped containers too"}`), nil
		}
		return dockerJSONResponse(http.StatusOK, `[{"Id":"c1","Names":["/aura-browser-a"]},{"Id":"c2","Names":["/aura-browser-b"]}]`), nil
	})
	boxes, err := NewDockerBackend(cli, "aura-sandbox:test", Resources{}).RunningBrowserBoxes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []BoxHandle{{ContainerID: "c1", IdentityID: "a", Kind: Browser}, {ContainerID: "c2", IdentityID: "b", Kind: Browser}}
	if !reflect.DeepEqual(boxes, want) {
		t.Fatalf("RunningBrowserBoxes = %+v, want %+v", boxes, want)
	}
}
