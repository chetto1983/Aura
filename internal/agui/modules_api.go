package agui

// modules_api.go serves the sellable modules (internal/modules): GET /api/admin/modules,
// PUT /api/admin/modules/{name} and PUT /api/admin/licence. The identity.create gate is the parent-mux mount in
// cmd/aura/serve_webui_musr.go. What a member needs, the names that are on, is in GET /api/me.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/chetto1983/aura/internal/modules"
)

const (
	moduleBodyMaxBytes = 1 << 10
	// licenceBodyMaxBytes leaves room for the mail around a licence, which itself is under 1 KiB.
	licenceBodyMaxBytes = 64 << 10
)

// ModuleStatus is one module as the cockpit shows it. State is its container's, in the words of
// GET /api/admin/sidecars.
type ModuleStatus struct {
	Name    string `json:"name"`
	On      bool   `json:"on"`
	Allowed bool   `json:"allowed"`
	// Reason is a modules.Reason, and Until when it ends; absent when it does not.
	Reason string     `json:"reason"`
	Until  *time.Time `json:"until,omitempty"`
	State  string     `json:"state"`
}

// ModulesPage is what an administrator sees. Installation is the code a licence is made out to,
// Customer whom the one in place was made for, empty without one.
type ModulesPage struct {
	Installation string         `json:"installation"`
	Customer     string         `json:"customer"`
	Modules      []ModuleStatus `json:"modules"`
}

// ModuleSwitch answers which modules are on, and turns one on or off.
type ModuleSwitch interface {
	On(ctx context.Context, name string) bool
	// Names is every module that is on, never nil.
	Names(ctx context.Context) []string
	Installation(ctx context.Context) (ModulesPage, error)
	// Switch answers modules.ErrUnknown for a name that is no module, and modules.ErrNotAllowed
	// for one that may not be on.
	Switch(ctx context.Context, name string, on bool, by string) error
	// SetLicence answers one of licenceRefusals' errors, and then the stored licence stays.
	SetLicence(ctx context.Context, text, by string) error
}

// SetModules wires the switch. Until then, as without a database, every module is on and the two
// admin routes answer 503.
func (s *Server) SetModules(m ModuleSwitch) { s.modules = m }

func (s *Server) registerModuleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/modules", s.handleModules)
	mux.HandleFunc("PUT /api/admin/modules/{name}", s.handleSwitchModule)
	mux.HandleFunc("PUT /api/admin/licence", s.handleSetLicence)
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
	if !s.modulesWired(w) {
		return
	}
	page, err := s.modules.Installation(r.Context())
	if err != nil {
		slog.Error("agui: could not read the modules", "err", err)
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "modules_unavailable"})
		return
	}
	writeJSON(w, page)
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
	case errors.Is(err, modules.ErrNotAllowed):
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "module_not_allowed"})
	case err != nil:
		slog.Error("agui: could not switch a module", "module", name, "err", err)
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "modules_unavailable"})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// licenceRefusals are the ways a licence is refused, each with the word the page explains.
var licenceRefusals = []struct {
	err  error
	word string
}{
	{modules.ErrMalformed, "licence_malformed"},
	{modules.ErrSeveral, "licence_several"},
	{modules.ErrSignature, "licence_signature"},
	{modules.ErrOtherInstallation, "licence_other_installation"},
	{modules.ErrExpired, "licence_expired"},
	{modules.ErrOlder, "licence_older"},
}

func (s *Server) handleSetLicence(w http.ResponseWriter, r *http.Request) {
	if !s.modulesWired(w) {
		return
	}
	var body struct {
		Licence string `json:"licence"`
	}
	if err := strictDecodeJSON(w, r, &body, decodeOpts{maxBytes: licenceBodyMaxBytes}); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "licence_malformed"})
		return
	}
	err := s.modules.SetLicence(r.Context(), body.Licence, scopedIdentityID(r.Context()))
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	for _, refusal := range licenceRefusals {
		if errors.Is(err, refusal.err) {
			writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": refusal.word})
			return
		}
	}
	slog.Error("agui: could not store the licence", "err", err)
	writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "modules_unavailable"})
}
