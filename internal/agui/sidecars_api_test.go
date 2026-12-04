package agui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSidecarsRoute(t *testing.T) {
	s := &Server{}
	s.SetSidecars(func() []SidecarStatus {
		return []SidecarStatus{{Name: "aura-stt", Backend: "stt", Wanted: false, State: "stopped", Health: "none"}}
	})
	rr := httptest.NewRecorder()
	s.Mux().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/admin/sidecars", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	var got map[string][]map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode %s: %v", rr.Body.String(), err)
	}
	want := map[string]any{"name": "aura-stt", "backend": "stt", "wanted": false, "state": "stopped", "health": "none"}
	if len(got["sidecars"]) != 1 || len(got["sidecars"][0]) != len(want) {
		t.Fatalf("body = %s, want one sidecar with exactly %v", rr.Body.String(), want)
	}
	for key, value := range want {
		if got["sidecars"][0][key] != value {
			t.Fatalf("%s = %v, want %v (body %s)", key, got["sidecars"][0][key], value, rr.Body.String())
		}
	}
}

// A native process has no loop: the route says so instead of reporting an empty set.
func TestSidecarsRouteUnwired(t *testing.T) {
	for _, s := range []*Server{{}, func() *Server { s := &Server{}; s.SetSidecars(nil); return s }()} {
		rr := httptest.NewRecorder()
		s.Mux().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/admin/sidecars", nil))
		if rr.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rr.Code)
		}
		var got map[string]string
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || got["error"] != "sidecars not configured" {
			t.Fatalf("body = %s, want {\"error\":\"sidecars not configured\"}", rr.Body.String())
		}
	}
}
