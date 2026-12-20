package agui

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/chetto1983/aura/internal/providerapp"
)

// ProviderAppsRelayRedirectURI is the one redirect URI every install registers in its Google Web
// client. Gofer builds the consent URL and the code exchange with its own copy, which compose.yaml
// sets to this value (GOOGLE_OAUTH_RELAY_URL), and TestMailSidecarsAreToldTheGoogleRelay keeps the
// two equal. The relay's address is fixed by design, which is why a constant is enough for the
// admin panel.
const ProviderAppsRelayRedirectURI = "https://chetto1983-aura-connect.pages.dev/google/callback/"

type providerAppStore interface {
	List(ctx context.Context) ([]providerapp.App, error)
	Get(ctx context.Context, provider string) (providerapp.App, error)
	Upsert(ctx context.Context, app providerapp.App, updatedBy string) error
}

// SetProviderApps wires the admin-set OAuth clients. Until it is called the provider-app routes
// answer 503.
func (s *Server) SetProviderApps(apps providerAppStore) { s.providerApps = apps }

type goferProviderApps interface {
	Push(ctx context.Context, app providerapp.App) error
}

// SetGoferProviderApps makes every provider-app save reach Gofer too.
func (s *Server) SetGoferProviderApps(gofer goferProviderApps) { s.goferApps = gofer }

// registerProviderAppRoutes mounts the two provider-app routes. The parent-mux mount in
// cmd/aura/serve_webui.go gates them: the list behind governance.write, which every identity
// holds, and the save behind identity.create, the admin capability.
func (s *Server) registerProviderAppRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/mail/provider-apps", s.handleProviderAppsList)
	mux.HandleFunc("PUT /api/mail/provider-apps/{provider}", s.handleProviderAppPut)
}

type providerAppStatus struct {
	Provider   string `json:"provider"`
	Configured bool   `json:"configured"`
}

type providerAppAdminStatus struct {
	providerAppStatus
	ClientID    string `json:"clientId"`
	TenantID    string `json:"tenantId"`
	SecretSet   bool   `json:"secretSet"`
	RedirectURI string `json:"redirectUri,omitempty"`
}

var errProviderAppsUnavailable = map[string]string{"error": "provider apps unavailable"}

// handleProviderAppsList serves GET /api/mail/provider-apps. A member learns only whether each
// managed provider is ready; the client ID and tenant are for the admin who edits them. The body
// depends on the caller, so no cache may keep it.
func (s *Server) handleProviderAppsList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.providerApps == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, errProviderAppsUnavailable)
		return
	}
	apps, err := s.providerApps.List(r.Context())
	if err != nil {
		slog.Error("provider apps: list failed", "err", err)
		writeJSONStatus(w, http.StatusServiceUnavailable, errProviderAppsUnavailable)
		return
	}
	byProvider := make(map[string]providerapp.App, len(apps))
	for _, app := range apps {
		byProvider[app.Provider] = app
	}
	admin := s.callerIsAdmin(r)
	views := make([]any, 0, len(providerapp.ManagedProviders()))
	for _, provider := range providerapp.ManagedProviders() {
		app, configured := byProvider[provider]
		views = append(views, providerAppView(provider, app, configured, admin))
	}
	writeJSON(w, map[string]any{"providers": views})
}

// handleProviderAppPut serves PUT /api/mail/provider-apps/{provider}.
func (s *Server) handleProviderAppPut(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	if !providerapp.Managed(provider) {
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "unknown provider"})
		return
	}
	if s.providerApps == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, errProviderAppsUnavailable)
		return
	}
	body, ok := readCappedBody(w, r)
	if !ok {
		return
	}
	var req struct {
		ClientID     string `json:"clientId"`
		TenantID     string `json:"tenantId"`
		ClientSecret string `json:"clientSecret"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	next := providerapp.App{
		Provider:     provider,
		ClientID:     strings.TrimSpace(req.ClientID),
		TenantID:     strings.TrimSpace(req.TenantID),
		ClientSecret: strings.TrimSpace(req.ClientSecret),
	}
	var stored *providerapp.App
	current, err := s.providerApps.Get(r.Context(), provider)
	switch {
	case err == nil:
		stored = &current
	case !errors.Is(err, providerapp.ErrNotConfigured):
		slog.Error("provider apps: read before save failed", "provider", provider, "err", err)
		writeJSONStatus(w, http.StatusServiceUnavailable, errProviderAppsUnavailable)
		return
	}
	if err := providerapp.Validate(next, stored); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	updatedBy, _ := principalIdentityID(r)
	err = s.providerApps.Upsert(r.Context(), next, updatedBy)
	if errors.Is(err, providerapp.ErrStale) {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		slog.Error("provider apps: save failed", "provider", provider, "err", err)
		writeJSONStatus(w, http.StatusServiceUnavailable, errProviderAppsUnavailable)
		return
	}
	s.pushProviderAppToGofer(r.Context(), provider)
	saved := next
	saved.SecretSet = provider == providerapp.Google
	writeJSON(w, providerAppView(provider, saved, true, true))
}

// pushProviderAppToGofer hands the saved app to Gofer. It reads the app back because a Google
// save that keeps the secret carries none. The save already stands, so a failure is logged and
// the boot push hands the app over again (cmd/aura/serve_provider_apps.go).
func (s *Server) pushProviderAppToGofer(ctx context.Context, provider string) {
	if s.goferApps == nil {
		return
	}
	app, err := s.providerApps.Get(ctx, provider)
	if err == nil {
		err = s.goferApps.Push(context.WithoutCancel(ctx), app)
	}
	if err != nil {
		slog.Error("provider apps: Gofer did not take the saved app", "provider", provider, "err", err)
	}
}

func providerAppView(provider string, app providerapp.App, configured, admin bool) any {
	status := providerAppStatus{Provider: provider, Configured: configured}
	if !admin {
		return status
	}
	view := providerAppAdminStatus{
		providerAppStatus: status,
		ClientID:          app.ClientID,
		TenantID:          app.Tenant(),
		SecretSet:         app.SecretSet,
	}
	if provider == providerapp.Google {
		view.RedirectURI = ProviderAppsRelayRedirectURI
	}
	return view
}
