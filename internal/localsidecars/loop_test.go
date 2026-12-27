package localsidecars

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// fakeEngine answers Observe from a per-name table and counts the calls that change state.
type fakeEngine struct {
	observed   map[string]Observed
	observeErr error
	startErr   error
	stopErr    error
	starts     []string
	stops      []string
}

func (f *fakeEngine) Observe(_ context.Context, name string) (Observed, error) {
	return f.observed[name], f.observeErr
}

func (f *fakeEngine) Start(_ context.Context, name string) error {
	f.starts = append(f.starts, name)
	return f.startErr
}

func (f *fakeEngine) Stop(_ context.Context, name string) error {
	f.stops = append(f.stops, name)
	return f.stopErr
}

var stt = []Sidecar{{Name: "aura-stt", Backend: STT}}

func newTestLoop(engine Engine, wanted bool) *Loop {
	return NewLoop(engine, func(context.Context) map[Backend]bool { return map[Backend]bool{STT: wanted} }, stt)
}

func onlyStatus(t *testing.T, l *Loop) Status {
	t.Helper()
	got := l.Snapshot()
	if len(got) != 1 {
		t.Fatalf("Snapshot = %v, want one sidecar", got)
	}
	return got[0]
}

func TestLoopStopsUnwantedRunning(t *testing.T) {
	engine := &fakeEngine{observed: map[string]Observed{"aura-stt": {Exists: true, Running: true, Health: HealthHealthy}}}
	l := newTestLoop(engine, false)
	l.tick(context.Background())
	if len(engine.stops) != 1 || len(engine.starts) != 0 {
		t.Fatalf("stops=%v starts=%v, want one stop and no start", engine.stops, engine.starts)
	}
	want := Status{Name: "aura-stt", Backend: STT, Wanted: false, State: StateStopped, Health: HealthNone}
	if got := onlyStatus(t, l); got != want {
		t.Fatalf("status = %+v, want %+v", got, want)
	}

	// The updater's `compose up -d` starts it again: the next tick stops it again.
	l.tick(context.Background())
	if len(engine.stops) != 2 {
		t.Fatalf("stops = %v, want a second stop", engine.stops)
	}
}

// The steady state in cloud mode: the container stays stopped and the loop does nothing.
func TestLoopLeavesUnwantedStoppedAlone(t *testing.T) {
	engine := &fakeEngine{observed: map[string]Observed{"aura-stt": {Exists: true, Health: HealthNone}}}
	l := newTestLoop(engine, false)
	if next := l.tick(context.Background()); next != interval {
		t.Fatalf("next = %v, want %v", next, interval)
	}
	if len(engine.starts)+len(engine.stops) != 0 {
		t.Fatalf("starts=%v stops=%v, want no call", engine.starts, engine.stops)
	}
	if got := onlyStatus(t, l); got.State != StateStopped || got.Wanted {
		t.Fatalf("status = %+v, want stopped and unwanted", got)
	}
}

func TestLoopFailedStopStaysRunning(t *testing.T) {
	engine := &fakeEngine{
		observed: map[string]Observed{"aura-stt": {Exists: true, Running: true, Health: HealthHealthy}},
		stopErr:  errors.New("permission denied"),
	}
	l := newTestLoop(engine, false)
	l.tick(context.Background())
	if got := onlyStatus(t, l); got.State != StateRunning || got.Health != HealthHealthy {
		t.Fatalf("status = %+v, want running and healthy after a failed stop", got)
	}
}

func TestLoopStartsOncePerProcess(t *testing.T) {
	engine := &fakeEngine{
		observed: map[string]Observed{"aura-stt": {Exists: true, Health: HealthNone}},
		startErr: errors.New("port is already allocated"),
	}
	l := newTestLoop(engine, true)
	l.tick(context.Background())
	l.tick(context.Background())
	if len(engine.starts) != 1 {
		t.Fatalf("starts = %v, want exactly one", engine.starts)
	}
	if got := onlyStatus(t, l); got.State != StateStartFailed || !got.Wanted {
		t.Fatalf("status = %+v, want start_failed and wanted", got)
	}
}

func TestLoopStartThatDoesNotStayUpIsStartFailed(t *testing.T) {
	engine := &fakeEngine{observed: map[string]Observed{"aura-stt": {Exists: true, Health: HealthNone}}}
	l := newTestLoop(engine, true)
	if next := l.tick(context.Background()); next != settleInterval {
		t.Fatalf("next tick after a start = %v, want the settle interval %v", next, settleInterval)
	}
	if got := onlyStatus(t, l); got.State != StateStarting {
		t.Fatalf("status after the start = %+v, want starting", got)
	}
	// The container exited again before the next tick: no second start.
	l.tick(context.Background())
	if len(engine.starts) != 1 {
		t.Fatalf("starts = %v, want exactly one", engine.starts)
	}
	if got := onlyStatus(t, l); got.State != StateStartFailed {
		t.Fatalf("status = %+v, want start_failed", got)
	}
}

func TestLoopStartedContainerReportsItsHealth(t *testing.T) {
	engine := &fakeEngine{observed: map[string]Observed{"aura-stt": {Exists: true, Health: HealthNone}}}
	l := newTestLoop(engine, true)
	l.tick(context.Background())

	for _, tc := range []struct {
		health    string
		wantState string
		wantNext  time.Duration
	}{
		{HealthStarting, StateStarting, settleInterval},
		// A first STT boot on a slow line downloads past its start_period: unhealthy, still running.
		{HealthUnhealthy, StateRunning, settleInterval},
		{HealthHealthy, StateRunning, interval},
	} {
		engine.observed["aura-stt"] = Observed{Exists: true, Running: true, Health: tc.health}
		if next := l.tick(context.Background()); next != tc.wantNext {
			t.Fatalf("health %s: next = %v, want %v", tc.health, next, tc.wantNext)
		}
		if got := onlyStatus(t, l); got.State != tc.wantState || got.Health != tc.health {
			t.Fatalf("health %s: status = %+v, want state %s", tc.health, got, tc.wantState)
		}
	}
	if len(engine.starts) != 1 {
		t.Fatalf("starts = %v, want exactly one", engine.starts)
	}
}

// A container the loop started, that ran and was then stopped by hand, is stopped: it did start.
// The loop does not start it again in this process.
func TestLoopStartedThenStoppedIsStopped(t *testing.T) {
	engine := &fakeEngine{observed: map[string]Observed{"aura-stt": {Exists: true, Health: HealthNone}}}
	l := newTestLoop(engine, true)
	l.tick(context.Background())
	engine.observed["aura-stt"] = Observed{Exists: true, Running: true, Health: HealthHealthy}
	l.tick(context.Background())
	engine.observed["aura-stt"] = Observed{Exists: true, Health: HealthNone}
	for range 2 {
		l.tick(context.Background())
		if got := onlyStatus(t, l); got.State != StateStopped || !got.Wanted {
			t.Fatalf("status = %+v, want stopped and wanted", got)
		}
	}
	if len(engine.starts) != 1 {
		t.Fatalf("starts = %v, want exactly one", engine.starts)
	}
}

// `docker compose up -d --wait` (scripts/install.sh) fails when a container it waits on exits
// before it is healthy (measured 2026-12-04: "container aura-tts exited (137)"). An unwanted
// container that is starting is left to finish, and stopped one settle tick after it settles.
func TestLoopLetsAnUnwantedStartingContainerSettle(t *testing.T) {
	for _, settled := range []string{HealthHealthy, HealthUnhealthy} {
		engine := &fakeEngine{observed: map[string]Observed{"aura-stt": {Exists: true, Running: true, Health: HealthStarting}}}
		l := newTestLoop(engine, false)
		for _, step := range []struct {
			health    string
			wantState string
			wantNext  time.Duration
			wantStops int
		}{
			{HealthStarting, StateStarting, settleInterval, 0},
			{HealthStarting, StateStarting, settleInterval, 0},
			{settled, StateStarting, settleInterval, 0},
			{settled, StateStopped, interval, 1},
		} {
			engine.observed["aura-stt"] = Observed{Exists: true, Running: true, Health: step.health}
			if next := l.tick(context.Background()); next != step.wantNext {
				t.Fatalf("%s, health %s: next = %v, want %v", settled, step.health, next, step.wantNext)
			}
			if got := onlyStatus(t, l); got.State != step.wantState {
				t.Fatalf("%s, health %s: status = %+v, want %s", settled, step.health, got, step.wantState)
			}
			if len(engine.stops) != step.wantStops {
				t.Fatalf("%s, health %s: stops = %v, want %d", settled, step.health, engine.stops, step.wantStops)
			}
		}
	}
}

// The saved settings can route a sidecar back and forth without a restart of Aura
// (aura-media-index reads them on each run). Each change of route allows one more start.
func TestLoopFollowsAChangeOfWanted(t *testing.T) {
	engine := &fakeEngine{observed: map[string]Observed{"aura-stt": {Exists: true, Health: HealthNone}}}
	wanted := false
	l := NewLoop(engine, func(context.Context) map[Backend]bool { return map[Backend]bool{STT: wanted} }, stt)
	for i, step := range []struct {
		wanted    bool
		observed  Observed
		wantState string
		starts    int
		stops     int
	}{
		{false, Observed{Exists: true, Health: HealthNone}, StateStopped, 0, 0},
		{true, Observed{Exists: true, Health: HealthNone}, StateStarting, 1, 0},
		{true, Observed{Exists: true, Running: true, Health: HealthHealthy}, StateRunning, 1, 0},
		{false, Observed{Exists: true, Running: true, Health: HealthHealthy}, StateStopped, 1, 1},
		{true, Observed{Exists: true, Health: HealthNone}, StateStarting, 2, 1},
	} {
		wanted = step.wanted
		engine.observed["aura-stt"] = step.observed
		l.tick(context.Background())
		got := onlyStatus(t, l)
		if got.State != step.wantState || got.Wanted != step.wanted {
			t.Fatalf("step %d: status = %+v, want %s and wanted=%v", i, got, step.wantState, step.wanted)
		}
		if len(engine.starts) != step.starts || len(engine.stops) != step.stops {
			t.Fatalf("step %d: starts=%v stops=%v, want %d and %d", i, engine.starts, engine.stops, step.starts, step.stops)
		}
	}
}

func TestLoopMissingNeverCreates(t *testing.T) {
	for _, wanted := range []bool{true, false} {
		engine := &fakeEngine{observed: map[string]Observed{}}
		l := newTestLoop(engine, wanted)
		l.tick(context.Background())
		if len(engine.starts)+len(engine.stops) != 0 {
			t.Fatalf("wanted=%v: starts=%v stops=%v, want no call on a missing container", wanted, engine.starts, engine.stops)
		}
		if got := onlyStatus(t, l); got.State != StateMissing {
			t.Fatalf("wanted=%v: status = %+v, want missing", wanted, got)
		}
	}
}

func TestLoopUnknownStopsNothing(t *testing.T) {
	engine := &fakeEngine{observeErr: errors.New("dial unix /var/run/docker.sock: connect: no such file or directory")}
	l := newTestLoop(engine, false)
	l.tick(context.Background())
	l.tick(context.Background())
	if len(engine.starts)+len(engine.stops) != 0 {
		t.Fatalf("starts=%v stops=%v, want nothing done while Docker does not answer", engine.starts, engine.stops)
	}
	if got := onlyStatus(t, l); got.State != StateUnknown || got.Health != HealthNone {
		t.Fatalf("status = %+v, want unknown", got)
	}
}

func TestLoopLeavesWantedRunningAlone(t *testing.T) {
	engine := &fakeEngine{observed: map[string]Observed{"aura-stt": {Exists: true, Running: true, Health: HealthHealthy}}}
	l := newTestLoop(engine, true)
	l.tick(context.Background())
	if len(engine.starts)+len(engine.stops) != 0 {
		t.Fatalf("starts=%v stops=%v, want no call", engine.starts, engine.stops)
	}
	want := Status{Name: "aura-stt", Backend: STT, Wanted: true, State: StateRunning, Health: HealthHealthy}
	if got := onlyStatus(t, l); got != want {
		t.Fatalf("status = %+v, want %+v", got, want)
	}
}

// The route is read at each tick, so before the first one the loop knows nothing, wanted included.
func TestLoopSnapshotBeforeFirstTickIsUnknown(t *testing.T) {
	l := newTestLoop(&fakeEngine{}, true)
	want := Status{Name: "aura-stt", Backend: STT, Wanted: false, State: StateUnknown, Health: HealthNone}
	if got := onlyStatus(t, l); got != want {
		t.Fatalf("status = %+v, want %+v", got, want)
	}
}

func TestLoopEndsWithContext(t *testing.T) {
	engine := &fakeEngine{observed: map[string]Observed{"aura-stt": {Exists: true, Running: true, Health: HealthHealthy}}}
	l := newTestLoop(engine, true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		l.Run(ctx)
		close(done)
	}()
	deadline := time.After(5 * time.Second)
	for onlyStatus(t, l).State != StateRunning {
		select {
		case <-deadline:
			t.Fatal("the first tick did not run at once")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not end with its context")
	}
}

// Found live on 2026-12-04: a `compose up -d` between two ticks left no trace, because the
// container went from stopped to stopped. Every stop the loop makes is logged; a state that
// does not change, and a failure that repeats, are not.
func TestLoopLogsEveryActionButNotEveryTick(t *testing.T) {
	var buf strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	engine := &fakeEngine{observed: map[string]Observed{"aura-stt": {Exists: true, Running: true, Health: HealthHealthy}}}
	l := newTestLoop(engine, false)
	l.tick(context.Background())
	l.tick(context.Background())
	if got := strings.Count(buf.String(), "action=stop"); got != 2 {
		t.Fatalf("logged %d stops, want 2:\n%s", got, buf.String())
	}

	buf.Reset()
	engine.observed["aura-stt"] = Observed{Exists: true, Health: HealthNone}
	l.tick(context.Background())
	if buf.Len() != 0 {
		t.Fatalf("a tick that changed nothing logged:\n%s", buf.String())
	}

	engine.observeErr = errors.New("dial unix /var/run/docker.sock: connect: no such file or directory")
	l.tick(context.Background())
	l.tick(context.Background())
	if got := strings.Count(buf.String(), "state=unknown"); got != 1 {
		t.Fatalf("logged %d unknown lines, want 1:\n%s", got, buf.String())
	}
}

// Nudge spares a person the minute until the next tick.
func TestLoopNudgeTicksNow(t *testing.T) {
	ticks := make(chan struct{}, 4)
	l := NewLoop(&fakeEngine{observed: map[string]Observed{}}, func(context.Context) map[Backend]bool {
		ticks <- struct{}{}
		return nil
	}, stt)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	for _, what := range []string{"the first tick", "the nudged tick"} {
		select {
		case <-ticks:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s never came", what)
		}
		l.Nudge()
	}
	cancel()
	<-done
}

func TestNilLoopHasNothingToSay(t *testing.T) {
	var l *Loop
	l.Nudge()
	if got := l.Snapshot(); got != nil {
		t.Fatalf("Snapshot = %v, want none", got)
	}
}

// Compose's depends_on does not reach a container Docker starts: the worker waits for the service
// to be healthy, or it would run on a database not migrated yet.
func TestLoopStartsASidecarAfterTheOneItNeeds(t *testing.T) {
	engine := &fakeEngine{observed: map[string]Observed{"app": {Exists: true}, "worker": {Exists: true}}}
	l := NewLoop(engine, func(context.Context) map[Backend]bool { return map[Backend]bool{"crm": true} },
		[]Sidecar{{Name: "app", Backend: "crm"}, {Name: "worker", Backend: "crm", After: "app"}})
	for i, step := range []struct {
		app    Observed
		starts int
	}{
		{Observed{Exists: true}, 1},
		{Observed{Exists: true, Running: true, Health: HealthStarting}, 1},
		{Observed{Exists: true, Running: true, Health: HealthUnhealthy}, 1},
		{Observed{Exists: true, Running: true, Health: HealthHealthy}, 2},
	} {
		engine.observed["app"] = step.app
		l.tick(t.Context())
		if len(engine.starts) != step.starts {
			t.Fatalf("step %d: starts = %v, want %d", i, engine.starts, step.starts)
		}
	}
	if engine.starts[1] != "worker" {
		t.Fatalf("starts = %v", engine.starts)
	}
}
