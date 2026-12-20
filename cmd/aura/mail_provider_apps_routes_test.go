package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/providerapp"
)

// memberIdentities holds exactly the capabilities every identity gets at provisioning, so it
// passes governance.write and fails identity.create — the line between member and admin.
type memberIdentities struct{ id string }

func (m memberIdentities) GetIdentityByID(_ context.Context, id string) (agui.Identity, error) {
	if id != m.id {
		return agui.Identity{}, errWiringNotFound
	}
	return agui.Identity{ID: id, Name: "member", Kind: "user"}, nil
}

func (m memberIdentities) HasCapability(_ context.Context, id, capability string) (bool, error) {
	return id == m.id && slices.Contains(identity.UserSet(), capability), nil
}

// roster is the agui server's own capability read, which decides what the GET shows.
type roster struct{ caps aguiIdentityStore }

func (r roster) ListIdentities(context.Context) ([]identity.Identity, error) { return nil, nil }
func (r roster) GetIdentityByID(context.Context, string) (identity.Identity, error) {
	return identity.Identity{}, errors.New("unused")
}
func (r roster) ListCapabilities(context.Context, string) ([]string, error) { return nil, nil }
func (r roster) GrantCapability(context.Context, string, string) error      { return nil }
func (r roster) RevokeCapability(context.Context, string, string) error     { return nil }
func (r roster) HasCapability(ctx context.Context, id, capability string) (bool, error) {
	return r.caps.HasCapability(ctx, id, capability)
}

type storedApps struct{ apps map[string]providerapp.App }

func (s storedApps) List(context.Context) ([]providerapp.App, error) {
	return slices.Collect(maps.Values(s.apps)), nil
}

func (s storedApps) Get(_ context.Context, provider string) (providerapp.App, error) {
	if app, ok := s.apps[provider]; ok {
		return app, nil
	}
	return providerapp.App{}, providerapp.ErrNotConfigured
}

func (s storedApps) Upsert(context.Context, providerapp.App, string) error { return nil }

// providerAppsHandler is the production handler over a real agui server, for one caller.
func providerAppsHandler(t *testing.T, caller aguiIdentityStore) http.Handler {
	t.Helper()
	const localID = "00000000-0000-0000-0000-000000000001"
	server := agui.NewServer(nil, nil, agui.ServerConfig{})
	server.SetIdentityAdmin(roster{caps: caller})
	server.SetProviderApps(storedApps{apps: map[string]providerapp.App{providerapp.Google: {
		Provider: providerapp.Google, ClientID: "g-cid", ClientSecret: "g-secret", SecretSet: true,
	}}})
	handler, err := newServeHandler(server.Mux(), authulaTestDeps(localID, caller), &fakeAuthulaProvider{}, "")
	if err != nil {
		t.Fatalf("newServeHandler: %v", err)
	}
	return handler
}

func serveWithSession(handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	addAuthulaSession(req)
	handler.ServeHTTP(rec, req)
	return rec
}

func TestProviderAppsRoutesAreMountedUnderMail(t *testing.T) {
	const localID = "00000000-0000-0000-0000-000000000001"
	admin := providerAppsHandler(t, adminIdentities{id: localID})
	member := providerAppsHandler(t, memberIdentities{id: localID})

	rec := serveWithSession(admin, http.MethodGet, "/api/mail/provider-apps", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"clientId":"g-cid"`) {
		t.Fatalf("admin GET = %d %s, want 200 with the client", rec.Code, rec.Body.String())
	}

	rec = serveWithSession(member, http.MethodGet, "/api/mail/provider-apps", "")
	var listed struct {
		Providers []map[string]any `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); rec.Code != http.StatusOK || err != nil || len(listed.Providers) != 3 {
		t.Fatalf("member GET = %d %s (%v), want 200 with three providers", rec.Code, rec.Body.String(), err)
	}
	for _, row := range listed.Providers {
		if keys := slices.Sorted(maps.Keys(row)); !slices.Equal(keys, []string{"configured", "provider"}) {
			t.Fatalf("member row %v, want only provider and configured", row)
		}
	}

	rec = serveWithSession(member, http.MethodPut, "/api/mail/provider-apps/google", `{"clientId":"c","clientSecret":"s"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("member PUT = %d, want 403", rec.Code)
	}

	for _, retired := range []struct{ method, target string }{
		{http.MethodGet, "/api/connect/pim/providers"},
		{http.MethodPut, "/api/connect/pim/providers/google"},
		{http.MethodGet, "/api/connect/pim/accounts"},
		{http.MethodPost, "/api/connect/pim/accounts"},
		{http.MethodPost, "/api/connect/pim/discover"},
	} {
		if rec := serveWithSession(admin, retired.method, retired.target, `{}`); rec.Code != http.StatusNotFound {
			t.Fatalf("admin %s %s = %d, want 404", retired.method, retired.target, rec.Code)
		}
	}
}
