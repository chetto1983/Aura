package agui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/idempotency"
)

const (
	testCurrentPassword = "admin-set-Secret1"
	testNewPassword     = "chosen-by-me-Secret2"
)

type fakePasswordChanger struct {
	err   error
	calls []struct{ identityID, current, next string }
}

func (f *fakePasswordChanger) ChangePassword(_ context.Context, identityID, current, next string) error {
	f.calls = append(f.calls, struct{ identityID, current, next string }{identityID, current, next})
	return f.err
}

func mePasswordBody(current, next string) string {
	return `{"current_password":"` + current + `","new_password":"` + next + `"}`
}

func postMePassword(s *Server, principal, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/me/password", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if principal != "" {
		req = withPrincipal(req, principal)
	}
	rec := httptest.NewRecorder()
	s.handleMePassword(rec, req)
	return rec
}

func TestMePasswordChangeAnswers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		err      error
		wantCode int
		wantBody string
	}{
		{name: "changed", wantCode: http.StatusNoContent},
		{name: "wrong current", err: ErrWrongCurrentPassword, wantCode: http.StatusBadRequest, wantBody: `{"error":"wrong_current_password"}`},
		{name: "same password", err: ErrPasswordResetSamePassword, wantCode: http.StatusBadRequest, wantBody: `{"error":"same_password"}`},
		{name: "backend failure", err: errors.New("authula down"), wantCode: http.StatusServiceUnavailable, wantBody: `{"error":"password_change_unavailable"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			changer := &fakePasswordChanger{err: tc.err}
			s := &Server{}
			s.SetPasswordChanger(changer)
			rec := postMePassword(s, testLocalID, mePasswordBody(testCurrentPassword, testNewPassword))
			if rec.Code != tc.wantCode || strings.TrimSpace(rec.Body.String()) != tc.wantBody {
				t.Fatalf("answer = %d %s, want %d %s", rec.Code, rec.Body.String(), tc.wantCode, tc.wantBody)
			}
			if len(changer.calls) != 1 {
				t.Fatalf("changer called %d times, want once", len(changer.calls))
			}
			if got := changer.calls[0]; got.identityID != testLocalID || got.current != testCurrentPassword || got.next != testNewPassword {
				t.Fatalf("changer got %+v", got)
			}
		})
	}
}

func TestMePasswordChangeRefusesBeforeTheBackend(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		principal string
		body      string
		wantCode  int
		wantBody  string
	}{
		{name: "no principal", body: mePasswordBody(testCurrentPassword, testNewPassword), wantCode: http.StatusUnauthorized, wantBody: `{"error":"unauthorized"}`},
		{name: "not JSON", principal: testLocalID, body: "current_password=x", wantCode: http.StatusBadRequest, wantBody: `{"error":"invalid_request"}`},
		{name: "no current password", principal: testLocalID, body: mePasswordBody("", testNewPassword), wantCode: http.StatusBadRequest, wantBody: `{"error":"invalid_request"}`},
		{name: "empty new password", principal: testLocalID, body: mePasswordBody(testCurrentPassword, ""), wantCode: http.StatusBadRequest, wantBody: `{"error":"invalid_request"}`},
		{name: "seven characters", principal: testLocalID, body: mePasswordBody(testCurrentPassword, "1234567"), wantCode: http.StatusBadRequest, wantBody: `{"error":"invalid_request"}`},
		{name: "oversized body", principal: testLocalID, body: mePasswordBody(testCurrentPassword, strings.Repeat("x", passwordResetBodyMaxBytes)), wantCode: http.StatusBadRequest, wantBody: `{"error":"invalid_request"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			changer := &fakePasswordChanger{}
			s := &Server{}
			s.SetPasswordChanger(changer)
			rec := postMePassword(s, tc.principal, tc.body)
			if rec.Code != tc.wantCode || strings.TrimSpace(rec.Body.String()) != tc.wantBody {
				t.Fatalf("answer = %d %s, want %d %s", rec.Code, rec.Body.String(), tc.wantCode, tc.wantBody)
			}
			if len(changer.calls) != 0 {
				t.Fatalf("the backend was called: %+v", changer.calls)
			}
		})
	}
}

func TestMePasswordChangeUnwiredAnswers503(t *testing.T) {
	t.Parallel()
	rec := postMePassword(&Server{}, testLocalID, mePasswordBody(testCurrentPassword, testNewPassword))
	if rec.Code != http.StatusServiceUnavailable || strings.TrimSpace(rec.Body.String()) != `{"error":"password_change_unavailable"}` {
		t.Fatalf("answer = %d %s, want 503", rec.Code, rec.Body.String())
	}
}

// The route is on Server.Mux, where the idempotency guard wraps it.
func TestMePasswordChangeIsMountedBehindTheIdempotencyGuard(t *testing.T) {
	t.Parallel()
	changer := &fakePasswordChanger{}
	s := NewServer(&scriptedRunner{}, nil, ServerConfig{})
	s.SetPasswordChanger(changer)
	s.SetOperationRegistry(&memoryHTTPRegistry{})
	s.SetIdempotencySecretKey(bytes.Repeat([]byte{3}, 32))
	req := withPrincipal(httptest.NewRequest(http.MethodPost, "/api/me/password",
		strings.NewReader(mePasswordBody(testCurrentPassword, testNewPassword))), testLocalID)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "me-password-1")
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || len(changer.calls) != 1 {
		t.Fatalf("answer = %d %s with %d calls, want 204 once", rec.Code, rec.Body.String(), len(changer.calls))
	}
}

// The idempotency ledger keeps a plain SHA-256 of the request: the bodies of the routes that carry
// a password or a provider app's client secret are fingerprinted with each secret replaced by its
// keyed HMAC, while the handler reads them whole.
func TestTheFingerprintHidesSecrets(t *testing.T) {
	t.Parallel()
	key := bytes.Repeat([]byte{9}, 32)
	for _, tc := range []struct {
		method, route, target string
		body                  func(secret string) string
	}{
		{http.MethodPost, "POST /api/me/password", "/api/me/password", func(secret string) string { return mePasswordBody(secret+"-old", secret+"-new") }},
		{http.MethodPost, "POST /api/auth/password-reset/complete", "/api/auth/password-reset/complete", func(secret string) string {
			return `{"resetToken":"tok","password":"` + secret + `"}`
		}},
		{http.MethodPut, "PUT /api/mail/provider-apps/{provider}", "/api/mail/provider-apps/google", func(secret string) string {
			return `{"clientId":"g-cid","clientSecret":"` + secret + `"}`
		}},
	} {
		meta, ok := httpMutationRoutes[tc.route]
		if !ok || !meta.HidesSecrets {
			t.Fatalf("%s: inventory entry %+v does not hide its secrets", tc.route, meta)
		}
		fingerprint := func(body string) ([32]byte, httpMutationIntent) {
			t.Helper()
			req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(body))
			intent, err := normalizeSecretMutation(key)(req, meta)
			if err != nil {
				t.Fatalf("%s: normalize: %v", tc.route, err)
			}
			if forwarded, _ := io.ReadAll(req.Body); string(forwarded) != body {
				t.Fatalf("%s: the handler would read %q, want the real body", tc.route, forwarded)
			}
			fp, err := idempotency.FingerprintTyped(intent)
			if err != nil {
				t.Fatalf("%s: fingerprint: %v", tc.route, err)
			}
			return fp, intent
		}
		a, intentA := fingerprint(tc.body("first-s3cret"))
		b, _ := fingerprint(tc.body("second-s3cret"))
		again, _ := fingerprint(tc.body("first-s3cret"))
		if a == b || a != again {
			t.Fatalf("%s: fingerprints do not follow the secrets (a==b %v, a==again %v)", tc.route, a == b, a == again)
		}
		if a == sha256.Sum256([]byte(tc.body("first-s3cret"))) || strings.Contains(string(intentA.Body), "first-s3cret") {
			t.Fatalf("%s: the intent keeps the secret: %s", tc.route, intentA.Body)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/me/password", strings.NewReader(`{"Current_Password":"third-s3cret","NEW_PASSWORD":"fourth-s3cret"}`))
	folded, err := normalizeSecretMutation(key)(req, httpMutationRoutes["POST /api/me/password"])
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if strings.Contains(string(folded.Body), "third-s3cret") || strings.Contains(string(folded.Body), "fourth-s3cret") {
		t.Fatalf("a case-folded field kept its value: %s", folded.Body)
	}
}

func TestSecretMutationNormalizerRefuses(t *testing.T) {
	t.Parallel()
	meta := httpMutationRoutes["POST /api/me/password"]
	key := bytes.Repeat([]byte{9}, 32)
	for _, tc := range []struct {
		name string
		key  []byte
		body string
	}{
		{name: "no key", body: mePasswordBody("a", "b")},
		{name: "not an object", key: key, body: `["current_password"]`},
		{name: "secret not a string", key: key, body: `{"current_password":7}`},
		{name: "not JSON", key: key, body: `{`},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/me/password", strings.NewReader(tc.body))
		if _, err := normalizeSecretMutation(tc.key)(req, meta); err == nil {
			t.Errorf("%s: normalized with no error", tc.name)
		}
	}
	empty := httptest.NewRequest(http.MethodPost, "/api/me/password", strings.NewReader(""))
	if intent, err := normalizeSecretMutation(key)(empty, meta); err != nil || len(intent.Body) != 0 {
		t.Fatalf("empty body: %+v, %v; want an empty intent", intent, err)
	}
}
