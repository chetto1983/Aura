package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/config"
)

func getSidecars(t *testing.T, srv *agui.Server) (int, []agui.SidecarStatus) {
	t.Helper()
	rr := httptest.NewRecorder()
	srv.Mux().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/admin/sidecars", nil))
	var body struct {
		Sidecars []agui.SidecarStatus `json:"sidecars"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	return rr.Code, body.Sidecars
}

// A native aura serve never touches its machine's containers.
func TestWireLocalSidecarsNativeLeavesThemAlone(t *testing.T) {
	t.Setenv("AURA_IN_CONTAINER", "")
	srv := agui.NewServer(nil, nil, agui.ServerConfig{})
	wireLocalSidecars(t.Context(), srv, &config.Config{STTCloudModel: "openai/whisper-large-v3"})
	if code, _ := getSidecars(t, srv); code != http.StatusServiceUnavailable {
		t.Fatalf("GET /api/admin/sidecars = %d, want 503 with no loop", code)
	}
}

// In the appliance, STT and TTS on the cloud stop the running aura-stt and aura-tts through the
// Docker API.
func TestWireLocalSidecarsStopsCloudRoutedSpeech(t *testing.T) {
	var mu sync.Mutex
	running := map[string]bool{"stt1": true, "tts1": true}
	stops := map[string]int{}
	docker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		id := path.Base(path.Dir(r.URL.Path)) // /v1.51/containers/<id>/json or …/<id>/stop
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[{"Id":"stt1","Names":["/aura-stt"]},{"Id":"tts1","Names":["/aura-tts"]}]`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/json"):
			if running[id] {
				_, _ = w.Write([]byte(`{"Id":"` + id + `","State":{"Status":"running","Running":true,"Health":{"Status":"healthy"}}}`))
				return
			}
			_, _ = w.Write([]byte(`{"Id":"` + id + `","State":{"Status":"exited","Running":false}}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/stop"):
			running[id] = false
			stops[id]++
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected Docker call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(docker.Close)
	t.Setenv("AURA_IN_CONTAINER", "1")
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(docker.URL, "http://"))
	t.Setenv("DOCKER_API_VERSION", "1.51")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	srv := agui.NewServer(nil, nil, agui.ServerConfig{})
	wireLocalSidecars(ctx, srv, &config.Config{
		STTBaseURL: "http://aura-stt:9000/v1", STTCloudModel: "openai/whisper-large-v3",
		TTSBaseURL: "http://aura-tts:8880/v1", TTSModel: "hexgrad/kokoro-82m",
	})

	want := []agui.SidecarStatus{
		{Name: "aura-stt", Backend: "stt", Wanted: false, State: "stopped", Health: "none"},
		{Name: "aura-tts", Backend: "tts", Wanted: false, State: "stopped", Health: "none"},
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		code, got := getSidecars(t, srv)
		if code == http.StatusOK && slices.Equal(got, want) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("GET /api/admin/sidecars = %d %+v, want %+v", code, got, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if stops["stt1"] != 1 || stops["tts1"] != 1 {
		t.Fatalf("stops = %v, want one each", stops)
	}
}
