package agui

// modules_api.go serves the sellable modules (internal/modules): GET /api/admin/modules and
// PUT /api/admin/modules/{name}. The identity.create gate is the parent-mux mount in
// cmd/aura/serve_webui_musr.go. What a member needs, the names that are on, is in GET /api/me.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/chetto1983/aura/internal/modules"
)

const moduleBodyMaxBytes = 1 << 10

// ModuleStatus is one module as the cockpit shows it. State is its container's, in the words of
// GET /api/admin/sidecars.
type ModuleStatus struct {
	Name  string `json:"name"`
	On    bool   `json:"on"`
	State string `json:"state"`
}

// ModuleSwitch answers which modules are on, and turns one on or off.
type ModuleSwitch interface {
	On(ctx context.Context, name string) bool
	// Names is every module that is on, never nil.
	Names(ctx context.Context) []string
	Modules(ctx context.Context) []ModuleStatus
	// Switch answers modules.ErrUnknown for a name that is no module.
	Switch(ctx context.Context, name string, on bool, by string) error
}

// SetModules wires the switch. Until then, as without a database, every module is on and the two
// admin routes answer 503.
func (s *Server) SetModules(m ModuleSwitch) { s.modules = m }

func (s *Server) registerModuleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/modules", s.handleModules)
	mux.HandleFunc("PUT /api/admin/modules/{name}", s.handleSwitchModule)
}

func (s *Server) moduleNames(ctx context.Context) []string {
	if s.modules == nil {
		return (*modules.Gate)(nil).Names(ctx)
	}
	return s.modules.Names(ctx)
}

// moduleOff answers 404 module_off, and reports true, when name is a module that is off.
func (s *Server) moduleOff(w http.ResponseWriter, r *http.Request, name string) bool {
	if s.modules == nil || s.modules.On(r.Context(), name) {
		return false
	}
	writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "module_off"})
	return true
}

func (s *Server) modulesWired(w http.ResponseWriter) bool {
	if s.modules == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "modules_unavailable"})
		return false
	}
	return true
}

func (s *Server) handleModules(w http.ResponseWriter, r *http.Request) {
	if s.modulesWired(w) {
		writeJSON(w, map[string][]ModuleStatus{"modules": s.modules.Modules(r.Context())})
	}
}

func (s *Server) handleSwitchModule(w http.ResponseWriter, r *http.Request) {
	if !s.modulesWired(w) {
		return
	}
	var body struct {
		On *bool `json:"on"`
	}
	if err := strictDecodeJSON(w, r, &body, decodeOpts{maxBytes: moduleBodyMaxBytes}); err != nil || body.On == nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "module_invalid"})
		return
	}
	name := r.PathValue("name")
	err := s.modules.Switch(r.Context(), name, *body.On, scopedIdentityID(r.Context()))
	switch {
	case errors.Is(err, modules.ErrUnknown):
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "module_unknown"})
	case err != nil:
		slog.Error("agui: could not switch a module", "module", name, "err", err)
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "modules_unavailable"})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
