package localsidecars

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/client"
)

// fakeEngineAPI is the slice of the Docker Engine API the engine calls, answering as the
// daemon measured on 2026-12-04 does: start and stop 204, then 304 when already done.
type fakeEngineAPI struct {
	mu         sync.Mutex
	exists     bool
	inspect    string // the State object of the inspect answer
	inspect404 bool
	calls      []string
}

func (f *fakeEngineAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.Path[strings.Index(r.URL.Path[1:], "/")+1:] // drop the /v1.xx prefix
	f.calls = append(f.calls, r.Method+" "+path)
	switch {
	case r.Method == http.MethodGet && path == "/containers/json":
		if !f.exists {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`[{"Id":"c0ffee","Names":["/aura-stt"]}]`))
	case r.Method == http.MethodGet && path == "/containers/c0ffee/json":
		if f.inspect404 {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "No such container: c0ffee"})
			return
		}
		_, _ = w.Write([]byte(`{"Id":"c0ffee","Name":"/aura-stt","State":` + f.inspect + `}`))
	case r.Method == http.MethodPost && path == "/containers/c0ffee/start":
		w.WriteHeader(f.toggle(`"Running":true`, `{"Status":"running","Running":true,"Health":{"Status":"starting"}}`))
	case r.Method == http.MethodPost && path == "/containers/c0ffee/stop":
		w.WriteHeader(f.toggle(`"Running":false`, `{"Status":"exited","Running":false,"Health":{"Status":"unhealthy"}}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// toggle answers 304 when the container is already in the target state, else moves it there.
func (f *fakeEngineAPI) toggle(marker, next string) int {
	if strings.Contains(f.inspect, marker) {
		return http.StatusNotModified
	}
	f.inspect = next
	return http.StatusNoContent
}

func newDockerTestEngine(t *testing.T, api http.Handler) Engine {
	t.Helper()
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	cli, err := client.New(client.WithHost("tcp://"+strings.TrimPrefix(srv.URL, "http://")), client.WithAPIVersion("1.51"))
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	return NewDockerEngine(cli)
}

func TestEngineDocker(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		state string
		want  Observed
	}{
		{"running and healthy", `{"Status":"running","Running":true,"Health":{"Status":"healthy"}}`, Observed{Exists: true, Running: true, Health: HealthHealthy}},
		{"running, health starting", `{"Status":"running","Running":true,"Health":{"Status":"starting"}}`, Observed{Exists: true, Running: true, Health: HealthStarting}},
		{"running without a healthcheck", `{"Status":"running","Running":true}`, Observed{Exists: true, Running: true, Health: HealthNone}},
		{"exited with stale health", `{"Status":"exited","Running":false,"Health":{"Status":"unhealthy"}}`, Observed{Exists: true, Health: HealthNone}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := newDockerTestEngine(t, &fakeEngineAPI{exists: true, inspect: tc.state})
			got, err := engine.Observe(ctx, "aura-stt")
			if err != nil || got != tc.want {
				t.Fatalf("Observe = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}

	t.Run("list empty is not existing", func(t *testing.T) {
		engine := newDockerTestEngine(t, &fakeEngineAPI{})
		got, err := engine.Observe(ctx, "aura-stt")
		if err != nil || got != (Observed{}) {
			t.Fatalf("Observe = %+v, %v; want not existing", got, err)
		}
		if err := engine.Start(ctx, "aura-stt"); err == nil {
			t.Fatal("Start of a missing container succeeded; it must never be created")
		}
	})

	t.Run("start and stop, each twice", func(t *testing.T) {
		api := &fakeEngineAPI{exists: true, inspect: `{"Status":"exited","Running":false}`}
		engine := newDockerTestEngine(t, api)
		for _, step := range []func(context.Context, string) error{engine.Start, engine.Start, engine.Stop, engine.Stop} {
			if err := step(ctx, "aura-stt"); err != nil {
				t.Fatalf("calls %v: %v, want 204 and 304 both to succeed", api.calls, err)
			}
		}
		var writes []string
		for _, call := range api.calls {
			if strings.HasPrefix(call, http.MethodPost) {
				writes = append(writes, call)
			}
		}
		want := []string{"POST /containers/c0ffee/start", "POST /containers/c0ffee/start", "POST /containers/c0ffee/stop", "POST /containers/c0ffee/stop"}
		if strings.Join(writes, ",") != strings.Join(want, ",") {
			t.Fatalf("writes = %v, want %v (by the listed ID, nothing created or removed)", writes, want)
		}
	})

	t.Run("a connection refused is an error", func(t *testing.T) {
		cli, err := client.New(client.WithHost("tcp://127.0.0.1:1"), client.WithAPIVersion("1.51"))
		if err != nil {
			t.Fatalf("client.New: %v", err)
		}
		defer func() { _ = cli.Close() }()
		if _, err := NewDockerEngine(cli).Observe(ctx, "aura-stt"); err == nil {
			t.Fatal("Observe against a dead daemon succeeded; it must be unknown, not stopped")
		}
	})
}

func TestEngineMissingIs404(t *testing.T) {
	engine := newDockerTestEngine(t, &fakeEngineAPI{exists: true, inspect404: true})
	got, err := engine.Observe(context.Background(), "aura-stt")
	if err != nil || got != (Observed{}) {
		t.Fatalf("Observe = %+v, %v; want not existing (removed between list and inspect)", got, err)
	}
}
