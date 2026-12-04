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
	return NewLoop(engine, map[Backend]bool{STT: wanted}, stt)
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
		{HealthUnhealthy, StateRunning, interval},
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

func TestLoopSnapshotBeforeFirstTickIsUnknown(t *testing.T) {
	l := newTestLoop(&fakeEngine{}, true)
	want := Status{Name: "aura-stt", Backend: STT, Wanted: true, State: StateUnknown, Health: HealthNone}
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
