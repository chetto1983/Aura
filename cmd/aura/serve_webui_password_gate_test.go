package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/webauth"
)

// mcpOAuthAuthulaProvider mounts the MCP OAuth routes. Its server is never reached: the gate
// refuses a marked session before the authorize handler runs.
type mcpOAuthAuthulaProvider struct {
	*fakeAuthulaProvider
}

func (mcpOAuthAuthulaProvider) MCPOAuth() *webauth.OAuthServer { return &webauth.OAuthServer{} }

// A marked session through the daemon's own parent mux: the SPA shell still loads so the change
// screen can render, the change screen's routes reach the AG-UI handler, and nothing else does.
func TestServeHandlerGivesAMarkedSessionOnlyTheChangeScreen(t *testing.T) {
	const localID = "00000000-0000-0000-0000-000000000001"
	auth := authulaTestDeps(localID, wiringIdentities{id: localID})
	auth.AccountState = func(*http.Request) (agui.AccountState, error) {
		return agui.AccountState{PasswordChangeRequired: true}, nil
	}
	var aguiHits []string
	aguiHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aguiHits = append(aguiHits, r.Method+" "+r.URL.Path)
		w.WriteHeader(http.StatusOK)
	})
	authula := &fakeAuthulaProvider{}
	handler, err := newServeHandler(aguiHandler, auth, mcpOAuthAuthulaProvider{authula}, "")
	if err != nil {
		t.Fatalf("newServeHandler: %v", err)
	}
	serve := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Accept", "text/html")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		addAuthulaSession(req)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	for _, path := range []string{"/", "/new", "/c/some-conversation", "/documents/x"} {
		rec := serve(http.MethodGet, path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<html") {
			t.Errorf("GET %s = %d, want the SPA shell", path, rec.Code)
		}
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/conversations"},
		{http.MethodPost, "/agent/run"},
		{http.MethodGet, "/agent/runs/r1/events"},
		{http.MethodGet, "/api/system/update"},
		{http.MethodPost, "/"},
		// The MCP authorize step would mint tokens from the marked session's cookie.
		{http.MethodGet, "/oauth/authorize"},
	} {
		if rec := serve(tc.method, tc.path); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "password_change_required") {
			t.Errorf("%s %s = %d %s, want 403 password_change_required", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/me"},
		{http.MethodPost, "/api/me/password"},
	} {
		if rec := serve(tc.method, tc.path); rec.Code != http.StatusOK {
			t.Errorf("%s %s = %d, want the AG-UI handler", tc.method, tc.path, rec.Code)
		}
	}
	if want := []string{"GET /api/me", "POST /api/me/password"}; strings.Join(aguiHits, ",") != strings.Join(want, ",") {
		t.Fatalf("AG-UI handler hits = %v, want %v", aguiHits, want)
	}
	if rec := serve(http.MethodPost, "/auth/sign-out"); rec.Code != http.StatusOK || len(authula.hits) != 1 {
		t.Fatalf("sign-out = %d with Authula hits %v, want it served", rec.Code, authula.hits)
	}
}

// The MCP authorize step resolves the cookie itself, so it must not be a public route: only
// then does RequireAuth, and its password-change gate, run in front of it.
func TestMCPAuthorizeStaysBehindRequireAuth(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize", nil)
	if isPublicMCPOAuthRoute(req) {
		t.Fatal("GET /oauth/authorize is public: a marked session would mint MCP tokens")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth/authorize", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/", func(http.ResponseWriter, *http.Request) {})
	shell := servedByShell(mux)
	if shell(req) {
		t.Fatal("the shell predicate claims the registered authorize route")
	}
	if !shell(httptest.NewRequest(http.MethodHead, "/c/x", nil)) || shell(httptest.NewRequest(http.MethodPost, "/c/x", nil)) {
		t.Fatal("the shell predicate must hold for GET/HEAD on the catch-all and only for them")
	}
}
