package agui

// sidecars_api.go is GET /api/admin/sidecars: the state of each local model sidecar, which Aura
// stops while the cockpit routes its backend to the cloud (internal/localsidecars). The
// identity.create gate is the parent-mux mount in cmd/aura/serve_webui_musr.go.

import "net/http"

// SidecarStatus is one local model sidecar as the cockpit shows it. It mirrors
// localsidecars.Status, so this package does not import the Docker side.
type SidecarStatus struct {
	Name    string `json:"name"`
	Backend string `json:"backend"`
	Wanted  bool   `json:"wanted"`
	State   string `json:"state"`
	Health  string `json:"health"`
}

// SetSidecars wires the loop's snapshot. Until then, and in a native process where no loop
// runs, the route answers 503.
func (s *Server) SetSidecars(snapshot func() []SidecarStatus) { s.sidecars = snapshot }

func (s *Server) registerSidecarRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/sidecars", s.handleSidecars)
}

func (s *Server) handleSidecars(w http.ResponseWriter, _ *http.Request) {
	if s.sidecars == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "sidecars not configured"})
		return
	}
	writeJSONStatus(w, http.StatusOK, map[string][]SidecarStatus{"sidecars": s.sidecars()})
}
