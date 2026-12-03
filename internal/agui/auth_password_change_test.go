package agui

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// markedDeps is testDeps whose session reads the given account state, with the Authula
// subtree mounted and "/" (and only "/") standing for the SPA shell's catch-all.
func markedDeps(state AccountState, err error) (AuthDeps, *int) {
	deps := testDeps("operator-secret")
	deps.AuthBasePath = "/auth"
	deps.ShellRoute = func(r *http.Request) bool { return r.Method == http.MethodGet && r.URL.Path == "/" }
	reads := new(int)
	deps.AccountState = func(*http.Request) (AccountState, error) {
		*reads++
		return state, err
	}
	return deps, reads
}

func sessionReq(deps AuthDeps, method, path string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
	req.AddCookie(sessionCookieFor(deps.LocalIdentityID))
	return req
}

func serveGated(deps AuthDeps, req *http.Request) (*httptest.ResponseRecorder, bool) {
	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	})
	rec := httptest.NewRecorder()
	RequireAuth(next, deps).ServeHTTP(rec, req)
	return rec, reached
}

func TestRequireAuthRefusesAMarkedSession(t *testing.T) {
	t.Parallel()
	marked, _ := markedDeps(AccountState{PasswordChangeRequired: true}, nil)

	refused := []struct{ method, path string }{
		{http.MethodGet, "/api/conversations"},
		{http.MethodPost, "/agent/run"},
		{http.MethodGet, "/oauth/authorize"},
		// Lookalikes of the exempt routes stay gated.
		{http.MethodGet, "/api/me/"},
		{http.MethodGet, "/api/meX"},
		{http.MethodHead, "/api/me"},
		{http.MethodPost, "/api/me"},
		{http.MethodGet, "/api/me/password"},
		{http.MethodPost, "/api/me/password/x"},
		{http.MethodPost, "/api/me/password/"},
	}
	for _, tc := range refused {
		rec, reached := serveGated(marked, sessionReq(marked, tc.method, tc.path))
		if reached || rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: reached=%v status=%d, want 403 before the handler", tc.method, tc.path, reached, rec.Code)
			continue
		}
		if body := strings.TrimSpace(rec.Body.String()); body != `{"error":"password_change_required"}` {
			t.Errorf("%s %s: body = %s", tc.method, tc.path, body)
		}
	}

	allowed := []struct{ method, path string }{
		{http.MethodGet, "/api/me"},
		{http.MethodPost, "/api/me/password"},
		{http.MethodPost, "/auth/sign-out"},
		{http.MethodGet, "/"},
	}
	for _, tc := range allowed {
		if rec, reached := serveGated(marked, sessionReq(marked, tc.method, tc.path)); !reached || rec.Code != http.StatusOK {
			t.Errorf("%s %s: reached=%v status=%d, want the handler", tc.method, tc.path, reached, rec.Code)
		}
	}
	// Outside AuthBasePath, a path that merely starts with "/auth" is an ordinary route.
	if rec, reached := serveGated(marked, sessionReq(marked, http.MethodPost, "/authX/sign-out")); reached || rec.Code != http.StatusForbidden {
		t.Errorf("/authX/sign-out: reached=%v status=%d, want 403", reached, rec.Code)
	}
}

func TestRequireAuthFailsClosedWhenTheMarkerCannotBeRead(t *testing.T) {
	t.Parallel()
	deps, _ := markedDeps(AccountState{}, errors.New("authula down"))
	for _, path := range []string{"/api/conversations", "/agent/run"} {
		rec, reached := serveGated(deps, sessionReq(deps, http.MethodPost, path))
		if reached || rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: reached=%v status=%d, want 503", path, reached, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "authula down") {
			t.Errorf("%s: the read error leaked into the body: %s", path, rec.Body.String())
		}
	}
	// The change screen's own routes never wait on the reader, so a reader failure cannot
	// lock a person out of the change.
	if rec, reached := serveGated(deps, sessionReq(deps, http.MethodPost, "/api/me/password")); !reached || rec.Code != http.StatusOK {
		t.Errorf("POST /api/me/password: reached=%v status=%d, want the handler", reached, rec.Code)
	}
}

func TestRequireAuthLetsAnUnmarkedSessionEverywhere(t *testing.T) {
	t.Parallel()
	deps, reads := markedDeps(AccountState{TOTPEnabled: true}, nil)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/conversations"},
		{http.MethodPost, "/agent/run"},
		{http.MethodGet, "/oauth/authorize"},
		{http.MethodGet, "/api/me"},
		{http.MethodPost, "/api/me/password"},
	} {
		if rec, reached := serveGated(deps, sessionReq(deps, tc.method, tc.path)); !reached || rec.Code != http.StatusOK {
			t.Errorf("%s %s: reached=%v status=%d, want the handler", tc.method, tc.path, reached, rec.Code)
		}
	}
	if *reads != 3 {
		t.Fatalf("the marker was read %d times, want once per gated route (3)", *reads)
	}
}

func TestRequireAuthReadsNoMarkerWithoutASession(t *testing.T) {
	t.Parallel()
	deps, reads := markedDeps(AccountState{PasswordChangeRequired: true}, nil)
	rec, reached := serveGated(deps, httptest.NewRequest(http.MethodGet, "/api/conversations", nil))
	if reached || rec.Code != http.StatusUnauthorized || *reads != 0 {
		t.Fatalf("no session: reached=%v status=%d reads=%d, want 401 and no read", reached, rec.Code, *reads)
	}
}

// Without a wired reader the gate is off: the daemon always wires one (cmd/aura
// TestAuthulaSessionDepsWireTheAccountState), so only auth-off tests and dev build it bare.
func TestRequireAuthWithoutAReaderHasNoPasswordGate(t *testing.T) {
	t.Parallel()
	deps := testDeps("operator-secret")
	if rec, reached := serveGated(deps, sessionReq(deps, http.MethodGet, "/api/conversations")); !reached || rec.Code != http.StatusOK {
		t.Fatalf("reached=%v status=%d, want the handler", reached, rec.Code)
	}
}
