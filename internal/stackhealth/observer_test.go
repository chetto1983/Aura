package stackhealth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/obs"
	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.uber.org/goleak"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

var (
	auraStart   = time.Date(2026, 12, 4, 9, 30, 0, 500_000_000, time.UTC)
	memoryStart = time.Date(2026, 12, 4, 9, 31, 0, 0, time.UTC)
	migrateRun  = time.Date(2026, 12, 4, 9, 29, 0, 0, time.UTC)
)

func TestContainerObserverExportsHealthAndStart(t *testing.T) {
	docker := &fakeDocker{containers: []fakeContainer{
		service("c-aura", "aura", "aura", running(auraStart, container.Healthy)),
		service("c-mcp", "aura-arcadedb-mcp", "arcadedb-mcp", running(memoryStart, "")),
		service("c-migrate", "aura-migrate", "aura-migrate", exited(migrateRun)),
	}}
	observer, reader := newTestObserver(t, docker, nil)

	observer.sample(t.Context())

	got := collect(t, reader)
	wantHealth := map[[2]string]int64{
		{"aura", "healthy"}:         1,
		{"arcadedb-mcp", "none"}:    1,
		{"aura-migrate", "stopped"}: 1,
	}
	assertHealth(t, got, wantHealth)
	wantStarted := map[string]int64{
		"aura":         auraStart.Unix(),
		"arcadedb-mcp": memoryStart.Unix(),
		"aura-migrate": migrateRun.Unix(),
	}
	assertStarted(t, got, wantStarted)
}

// A stopped container keeps the last health Docker recorded (measured 2026-12-04 in
// internal/localsidecars), so a stale unhealthy must read as stopped.
func TestContainerObserverReadsHealthOnlyWhileRunning(t *testing.T) {
	stale := exited(migrateRun)
	stale.Health = &container.Health{Status: container.Unhealthy}
	// Between two crashes moby sets Restarting with Running still true, and keeps the last
	// run's health; a paused container is Running too. Neither is up.
	restarting := running(memoryStart, container.Healthy)
	restarting.Status, restarting.Restarting = container.StateRestarting, true
	paused := running(memoryStart, container.Unhealthy)
	paused.Status, paused.Paused = container.StatePaused, true
	docker := &fakeDocker{containers: []fakeContainer{
		service("c-aura", "aura", "aura", running(auraStart, container.Starting)),
		service("c-mcp", "aura-arcadedb-mcp", "arcadedb-mcp", stale),
		service("c-pg", "aura-postgres", "postgres", running(memoryStart, container.Unhealthy)),
		service("c-odd", "aura-garage", "garage", running(memoryStart, "paused-ish")),
		service("c-loop", "aura-searxng", "searxng", restarting),
		service("c-paused", "aura-whatsapp", "whatsapp", paused),
	}}
	observer, reader := newTestObserver(t, docker, nil)

	observer.sample(t.Context())

	assertHealth(t, collect(t, reader), map[[2]string]int64{
		{"aura", "starting"}:        1,
		{"arcadedb-mcp", "stopped"}: 1,
		{"postgres", "unhealthy"}:   1,
		{"garage", "none"}:          1,
		{"searxng", "stopped"}:      1,
		{"whatsapp", "stopped"}:     1,
	})
}

func TestContainerObserverWithoutDockerExportsNothing(t *testing.T) {
	docker := &fakeDocker{containers: []fakeContainer{
		service("c-aura", "aura", "aura", running(auraStart, container.Healthy)),
	}}
	var logs bytes.Buffer
	observer, reader := newTestObserver(t, docker, &logs)

	observer.sample(t.Context())
	if got := collect(t, reader); len(got.health) != 1 {
		t.Fatalf("health series before the outage = %v, want one", got.health)
	}

	docker.setListErr(errors.New("dial unix /var/run/docker.sock: connect: no such file or directory"))
	observer.sample(t.Context())
	observer.sample(t.Context())
	got := collect(t, reader)
	if len(got.health) != 0 || len(got.started) != 0 {
		t.Fatalf("series during the outage = %v %v, want none: a stale value is a wrong one", got.health, got.started)
	}
	if n := strings.Count(logs.String(), "docker.sock"); n != 1 {
		t.Fatalf("outage logged %d times, want once:\n%s", n, logs.String())
	}

	docker.setListErr(nil)
	observer.sample(t.Context())
	if got := collect(t, reader); len(got.health) != 1 {
		t.Fatalf("health series after recovery = %v, want one", got.health)
	}
	if !strings.Contains(logs.String(), "recovered") {
		t.Fatalf("recovery not logged:\n%s", logs.String())
	}
}

func TestContainerObserverIgnoresOtherProjects(t *testing.T) {
	foreign := service("c-other-pg", "other-postgres", "postgres", running(memoryStart, container.Unhealthy))
	foreign.labels[projectLabel] = "someone-else"
	oneOff := service("c-run", "aura-aura-run-1", "aura", running(memoryStart, ""))
	oneOff.labels[oneOffLabel] = "True"
	docker := &fakeDocker{containers: []fakeContainer{
		service("c-aura", "aura", "aura", running(auraStart, container.Healthy)),
		foreign,
		oneOff,
	}}
	observer, reader := newTestObserver(t, docker, nil)

	observer.sample(t.Context())

	got := collect(t, reader)
	assertHealth(t, got, map[[2]string]int64{{"aura", "healthy"}: 1})
	assertStarted(t, got, map[string]int64{"aura": auraStart.Unix()})
}

func TestContainerObserverFailsClosedOnEveryDockerError(t *testing.T) {
	aura := service("c-aura", "aura", "aura", running(auraStart, container.Healthy))
	unlabelled := aura
	unlabelled.labels = map[string]string{}
	cases := map[string]*fakeDocker{
		"no containers":         {},
		"aura not found":        {containers: []fakeContainer{service("c-pg", "aura-postgres", "postgres", running(memoryStart, ""))}},
		"aura without project":  {containers: []fakeContainer{unlabelled}},
		"aura inspect fails":    {containers: []fakeContainer{aura}, inspectErr: map[string]error{"c-aura": errors.New("daemon busy")}},
		"service inspect fails": {containers: []fakeContainer{aura, service("c-pg", "aura-postgres", "postgres", running(memoryStart, ""))}, inspectErr: map[string]error{"c-pg": errors.New("daemon busy")}},
	}
	for name, docker := range cases {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			observer, reader := newTestObserver(t, docker, &logs)
			observer.sample(t.Context())
			got := collect(t, reader)
			if len(got.health) != 0 || len(got.started) != 0 {
				t.Fatalf("series = %v %v, want none", got.health, got.started)
			}
			if logs.Len() == 0 {
				t.Fatal("the failure was not logged")
			}
		})
	}
}

// A container removed between the list and its inspect is gone, not an error.
func TestContainerObserverSkipsAContainerRemovedMidSample(t *testing.T) {
	docker := &fakeDocker{
		containers: []fakeContainer{
			service("c-aura", "aura", "aura", running(auraStart, container.Healthy)),
			service("c-pg", "aura-postgres", "postgres", running(memoryStart, "")),
		},
		inspectErr: map[string]error{"c-pg": fmt.Errorf("no such container: %w", cerrdefs.ErrNotFound)},
	}
	observer, reader := newTestObserver(t, docker, nil)

	observer.sample(t.Context())

	assertHealth(t, collect(t, reader), map[[2]string]int64{{"aura", "healthy"}: 1})
}

func TestContainerObserverBoundaryInputs(t *testing.T) {
	neverStarted := exited(time.Time{})
	neverStarted.StartedAt = "0001-01-01T00:00:00Z"
	garbled := running(memoryStart, "")
	garbled.StartedAt = "yesterday"
	unlabelled := service("c-x", "aura-x", "", running(memoryStart, ""))
	delete(unlabelled.labels, serviceLabel)
	docker := &fakeDocker{containers: []fakeContainer{
		service("c-aura", "aura", "aura", running(auraStart, container.Healthy)),
		service("c-ocr", "aura-ocr-vl", "aura-ocr-vl", neverStarted),
		service("c-stt", "aura-stt", "aura-stt", garbled),
		service("c-nil", "aura-tts", "aura-tts", nil),
		unlabelled,
	}}
	observer, reader := newTestObserver(t, docker, nil)

	observer.sample(t.Context())

	got := collect(t, reader)
	assertHealth(t, got, map[[2]string]int64{
		{"aura", "healthy"}:        1,
		{"aura-ocr-vl", "stopped"}: 1,
		{"aura-stt", "none"}:       1,
		{"aura-tts", "stopped"}:    1,
		{"other", "none"}:          1,
	})
	assertStarted(t, got, map[string]int64{"aura": auraStart.Unix(), "other": memoryStart.Unix()})
}

// Two containers folding to one label must not flap: changes() would read the flap as restarts.
func TestContainerObserverKeepsTheLatestStartPerLabel(t *testing.T) {
	later := memoryStart.Add(time.Hour)
	docker := &fakeDocker{containers: []fakeContainer{
		service("c-aura", "aura", "aura", running(auraStart, container.Healthy)),
		service("c-new", "aura-new", "brand-new", running(later, container.Healthy)),
		service("c-old", "aura-old", "old-thing", running(memoryStart, "")),
	}}
	for range 5 {
		observer, reader := newTestObserver(t, docker, nil)
		observer.sample(t.Context())
		got := collect(t, reader)
		assertStarted(t, got, map[string]int64{"aura": auraStart.Unix(), "other": later.Unix()})
		assertHealth(t, got, map[[2]string]int64{{"aura", "healthy"}: 1, {"other", "healthy"}: 1})
		docker.containers[1], docker.containers[2] = docker.containers[2], docker.containers[1]
	}
}

func TestNewObserverValidatesItsConfig(t *testing.T) {
	if _, err := NewObserver(Config{}); err == nil {
		t.Fatal("an observer without Docker was accepted")
	}
	if _, err := NewObserver(Config{Docker: &fakeDocker{}, Interval: -time.Second}); err == nil {
		t.Fatal("a negative interval was accepted")
	}
	observer, err := NewObserver(Config{Docker: &fakeDocker{}})
	if err != nil {
		t.Fatal(err)
	}
	if observer.interval != 30*time.Second {
		t.Fatalf("default interval = %v, want 30s", observer.interval)
	}
	if err := observer.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestObserverRunTicksAndCloseJoins(t *testing.T) {
	docker := &fakeDocker{containers: []fakeContainer{
		service("c-aura", "aura", "aura", running(auraStart, container.Healthy)),
	}}
	provider := sdkmetric.NewMeterProvider()
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	observer, err := newObserver(provider.Meter(meterName), Config{Docker: docker, Interval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		observer.Run(t.Context())
	}()
	deadline := time.Now().Add(5 * time.Second)
	for docker.listCount() < 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if docker.listCount() < 3 {
		t.Fatalf("lists = %d, want the first sample plus ticks", docker.listCount())
	}
	if err := observer.Close(); err != nil {
		t.Fatal(err)
	}
	<-ran
	stopped := docker.listCount()
	time.Sleep(10 * time.Millisecond)
	if got := docker.listCount(); got != stopped {
		t.Fatalf("observer sampled after Close: %d then %d", stopped, got)
	}
	if err := observer.Close(); err != nil {
		t.Fatalf("second Close = %v, want nil", err)
	}
	observer.Run(t.Context())
	if got := docker.listCount(); got != stopped {
		t.Fatal("Run after Close sampled")
	}
}

func TestObserverCloseBeforeRunAndContextEnd(t *testing.T) {
	docker := &fakeDocker{}
	observer, _ := newTestObserver(t, docker, nil)
	if err := observer.Close(); err != nil {
		t.Fatal(err)
	}
	observer.Run(t.Context())
	if docker.listCount() != 0 {
		t.Fatal("Run after Close sampled")
	}

	other, _ := newTestObserver(t, docker, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	other.Run(ctx)
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
}

// The metric callback reads the snapshot while Run replaces it; -race checks the handover.
func TestObserverCallbackReadsDuringUpdates(t *testing.T) {
	docker := &fakeDocker{containers: []fakeContainer{
		service("c-aura", "aura", "aura", running(auraStart, container.Healthy)),
		service("c-pg", "aura-postgres", "postgres", running(memoryStart, "")),
	}}
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	observer, err := newObserver(provider.Meter(meterName), Config{Docker: docker, Interval: time.Millisecond, Logger: discard()})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() { observer.Run(t.Context()) })
	var flips atomic.Int64
	wg.Go(func() {
		for flips.Load() < 200 {
			if flips.Add(1)%2 == 0 {
				docker.setListErr(errors.New("flap"))
			} else {
				docker.setListErr(nil)
			}
			time.Sleep(50 * time.Microsecond)
		}
	})
	for range 200 {
		got := collect(t, reader)
		if n := len(got.health); n != 0 && n != 2 {
			t.Fatalf("a collect saw %d health series, want a whole snapshot (0 or 2)", n)
		}
	}
	for flips.Load() < 200 {
		time.Sleep(time.Millisecond)
	}
	if err := observer.Close(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
}

func newTestObserver(t *testing.T, docker Docker, logs *bytes.Buffer) (*Observer, *sdkmetric.ManualReader) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	logger := discard()
	if logs != nil {
		logger = slog.New(slog.NewTextHandler(logs, nil))
	}
	observer, err := newObserver(provider.Meter(meterName), Config{Docker: docker, Interval: time.Hour, Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = observer.Close() })
	return observer, reader
}

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

type observed struct {
	health  map[[2]string]int64
	started map[string]int64
}

func collect(t *testing.T, reader *sdkmetric.ManualReader) observed {
	t.Helper()
	var resources metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &resources); err != nil {
		t.Fatal(err)
	}
	got := observed{health: map[[2]string]int64{}, started: map[string]int64{}}
	healthName := obs.MustDescriptor(obs.ContainerHealthID).Name
	startedName := obs.MustDescriptor(obs.ContainerStartedAtID).Name
	for _, scope := range resources.ScopeMetrics {
		for _, m := range scope.Metrics {
			gauge, ok := m.Data.(metricdata.Gauge[int64])
			if !ok {
				t.Fatalf("%s data = %T, want an int64 gauge", m.Name, m.Data)
			}
			for _, point := range gauge.DataPoints {
				name, _ := point.Attributes.Value(attribute.Key(obs.AttributeContainer))
				switch m.Name {
				case healthName:
					state, _ := point.Attributes.Value(attribute.Key(obs.AttributeState))
					got.health[[2]string{name.AsString(), state.AsString()}] = point.Value
				case startedName:
					got.started[name.AsString()] = point.Value
				}
			}
		}
	}
	return got
}

func assertHealth(t *testing.T, got observed, want map[[2]string]int64) {
	t.Helper()
	if fmt.Sprint(got.health) != fmt.Sprint(want) {
		t.Fatalf("health series = %v, want %v", got.health, want)
	}
}

func assertStarted(t *testing.T, got observed, want map[string]int64) {
	t.Helper()
	if fmt.Sprint(got.started) != fmt.Sprint(want) {
		t.Fatalf("started_at series = %v, want %v", got.started, want)
	}
}

type fakeContainer struct {
	id     string
	name   string
	labels map[string]string
	state  *container.State
}

func service(id, name, svc string, state *container.State) fakeContainer {
	return fakeContainer{id: id, name: name, state: state, labels: map[string]string{
		projectLabel: "aura",
		serviceLabel: svc,
	}}
}

func running(started time.Time, health container.HealthStatus) *container.State {
	state := &container.State{Status: container.StateRunning, Running: true, StartedAt: started.Format(time.RFC3339Nano)}
	if health != "" {
		state.Health = &container.Health{Status: health}
	}
	return state
}

func exited(started time.Time) *container.State {
	return &container.State{Status: container.StateExited, StartedAt: started.Format(time.RFC3339Nano)}
}

// fakeDocker answers the two Engine calls the observer makes and honours the filters a real
// daemon would apply, so a missing filter shows as a wrong series.
type fakeDocker struct {
	mu         sync.Mutex
	containers []fakeContainer
	listErr    error
	inspectErr map[string]error
	lists      int
}

func (f *fakeDocker) setListErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listErr = err
}

func (f *fakeDocker) listCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists
}

func (f *fakeDocker) ContainerList(_ context.Context, options client.ContainerListOptions) (client.ContainerListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	if f.listErr != nil {
		return client.ContainerListResult{}, f.listErr
	}
	var result client.ContainerListResult
	for _, c := range f.containers {
		running := c.state != nil && c.state.Running
		if (!options.All && !running) || !matchesFilters(options.Filters, c) {
			continue
		}
		result.Items = append(result.Items, container.Summary{ID: c.id, Names: []string{"/" + c.name}, Labels: c.labels})
	}
	return result, nil
}

func (f *fakeDocker) ContainerInspect(_ context.Context, id string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.inspectErr[id]; err != nil {
		return client.ContainerInspectResult{}, err
	}
	for _, c := range f.containers {
		if c.id == id {
			return client.ContainerInspectResult{Container: container.InspectResponse{
				ID: c.id, Name: "/" + c.name, State: c.state, Config: &container.Config{Labels: c.labels},
			}}, nil
		}
	}
	return client.ContainerInspectResult{}, fmt.Errorf("no such container %s: %w", id, cerrdefs.ErrNotFound)
}

func matchesFilters(filters client.Filters, c fakeContainer) bool {
	for pattern := range filters["name"] {
		if !regexp.MustCompile(pattern).MatchString("/" + c.name) {
			return false
		}
	}
	for term := range filters["label"] {
		key, value, _ := strings.Cut(term, "=")
		if c.labels[key] != value {
			return false
		}
	}
	return true
}
