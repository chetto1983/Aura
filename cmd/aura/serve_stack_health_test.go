package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/obs"
	"github.com/chetto1983/aura/internal/stackhealth"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// The Prometheus names are what the alert rules and the VM checks query; the exporter derives
// them from the catalog name and unit, so only a real scrape proves them.
func TestStackHealthScrapesThroughRealObservabilityRuntime(t *testing.T) {
	runtime, err := obs.InitRuntime(t.Context(), obs.Config{
		Service:          "aura-stack-health-test",
		OtelExporter:     "none",
		EnablePrometheus: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Shutdown(context.Background()) })
	started := time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)
	observer, err := stackhealth.NewObserver(stackhealth.Config{Docker: oneAuraContainer{started: started}, Interval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	go observer.Run(t.Context())
	t.Cleanup(func() { _ = observer.Close() })

	var body string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		recorder := httptest.NewRecorder()
		runtime.MetricsHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		body = recorder.Body.String()
		if strings.Contains(body, "aura_container_started_at_seconds{") {
			break
		}
	}
	if !strings.Contains(body, `aura_container_health{container="aura",state="healthy"} 1`) {
		t.Fatalf("scrape lacks the aura health series:\n%s", body)
	}
	const prefix = `aura_container_started_at_seconds{container="aura"} `
	_, value, ok := strings.Cut(body, prefix)
	if !ok {
		t.Fatalf("scrape lacks the aura start series:\n%s", body)
	}
	value, _, _ = strings.Cut(value, "\n")
	seconds, err := strconv.ParseFloat(value, 64)
	if err != nil || int64(seconds) != started.Unix() {
		t.Fatalf("aura start = %q, want %d", value, started.Unix())
	}
}

// A Docker daemon that never answers must not hold the boot: the observer's first call is still
// waiting when startStackHealth has returned, and Close ends that call. Either one waiting on it
// would take the observer's whole 10 s sample timeout, which the 5 s waits below stay under.
func TestStackHealthWithoutDockerNeverBlocksTheBoot(t *testing.T) {
	daemon, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = daemon.Close() })
	calls := make(chan net.Conn, 8)
	go func() {
		for {
			conn, err := daemon.Accept()
			if err != nil {
				return
			}
			calls <- conn
		}
	}()
	t.Setenv("DOCKER_HOST", "tcp://"+daemon.Addr().String())

	booted := make(chan io.Closer, 1)
	go func() { booted <- startStackHealth(t.Context()) }()
	select {
	case conn := <-calls:
		t.Cleanup(func() { _ = conn.Close() })
	case <-time.After(5 * time.Second):
		t.Fatal("the observer never called Docker")
	}
	var closer io.Closer
	select {
	case closer = <-booted:
	case <-time.After(5 * time.Second):
		t.Fatal("the boot waited on a Docker call nobody answers")
	}
	if closer == nil {
		t.Fatal("a well-formed DOCKER_HOST must still start the observer")
	}
	closed := make(chan error, 1)
	go func() { closed <- closer.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close waited on a Docker call nobody answers")
	}

	t.Setenv("DOCKER_HOST", "tcp://[not-a-host")
	if closer := startStackHealth(t.Context()); closer != nil {
		_ = closer.Close()
		t.Fatal("a malformed DOCKER_HOST must leave the metrics off, not fail")
	}
}

func TestServeObservabilityAbortClosesStackHealth(t *testing.T) {
	health := &fakeCloser{}
	component := &serveObservability{stackHealth: health}
	if err := component.abort(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !health.closed.Load() {
		t.Fatal("observability abort did not close the stack health observer")
	}
}

type fakeCloser struct {
	closed atomic.Bool
}

func (f *fakeCloser) Close() error {
	f.closed.Store(true)
	return nil
}

type oneAuraContainer struct {
	started time.Time
}

func (oneAuraContainer) ContainerList(context.Context, client.ContainerListOptions) (client.ContainerListResult, error) {
	return client.ContainerListResult{Items: []container.Summary{{
		ID: "c-aura", Names: []string{"/aura"},
		Labels: map[string]string{"com.docker.compose.project": "aura", "com.docker.compose.service": "aura"},
	}}}, nil
}

func (c oneAuraContainer) ContainerInspect(context.Context, string, client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	return client.ContainerInspectResult{Container: container.InspectResponse{
		ID:     "c-aura",
		Config: &container.Config{Labels: map[string]string{"com.docker.compose.project": "aura"}},
		State: &container.State{
			Running: true, StartedAt: c.started.Format(time.RFC3339Nano),
			Health: &container.Health{Status: container.Healthy},
		},
	}}, nil
}
