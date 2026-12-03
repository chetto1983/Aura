//go:build db_integration

// The account facts /api/me reports, read against a real Authula on the isolated schema,
// through the same /auth/totp/* calls the cockpit's security section makes.
//
//	go test -tags db_integration ./internal/webauth -run TestAccountState -count=1 -p 1

package webauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAccountStateReportsTOTPAndMarker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	provider, _, _ := newMultiUserProvider(t, ctx)
	handler := provider.Handler()
	email, password := enrollPasswordUser(t, ctx, provider, "account-state")
	users := provider.CoreServices().UserService
	user, err := users.GetByEmail(ctx, email)
	if err != nil || user == nil {
		t.Fatalf("read the enrolled user: %v", err)
	}
	validator := NewValidator(provider, fakeResolver{byUser: map[string]string{user.ID: "identity-account-state"}})
	stateOf := func(session *http.Cookie) AccountState {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.AddCookie(session)
		state, err := validator.AccountState(req)
		if err != nil {
			t.Fatalf("AccountState: %v", err)
		}
		return state
	}

	session := requireSetCookie(t, serve(handler, cockpitAuthPost("/auth/email-password/sign-in", signInBody(email, password))), SessionCookieName)
	if got := stateOf(session); got != (AccountState{}) {
		t.Fatalf("a fresh user reads %+v, want both false", got)
	}

	// Two "Attiva" clicks: the second enable replaces the pending secret, so the first QR's
	// code is refused and TOTP stays off. The browser sends its session cookie along.
	staleSecret, _ := enableTOTP(t, handler, session)
	secret, pending := enableTOTP(t, handler, session)
	stale := cockpitTOTPVerify(pending, totpCode(t, staleSecret, time.Now()))
	stale.AddCookie(session)
	if rec := serve(handler, stale); rec.Code != http.StatusUnauthorized {
		t.Fatalf("verify with the stale secret answered %d %s, want 401", rec.Code, strings.TrimSpace(rec.Body.String()))
	}
	if got := stateOf(session); got.TOTPEnabled {
		t.Fatal("a refused verify left TOTP enabled")
	}

	verify := cockpitTOTPVerify(pending, totpCode(t, secret, time.Now()))
	verify.AddCookie(session)
	verified := serve(handler, verify)
	if verified.Code != http.StatusOK {
		t.Fatalf("verify answered %d %s, want 200", verified.Code, strings.TrimSpace(verified.Body.String()))
	}
	session = requireSetCookie(t, verified, SessionCookieName)
	if got := stateOf(session); got != (AccountState{TOTPEnabled: true}) {
		t.Fatalf("after verify reads %+v, want TOTP on and no marker", got)
	}

	user.Metadata = map[string]any{MustChangePasswordKey: true}
	if _, err := users.Update(ctx, user); err != nil {
		t.Fatalf("mark the user: %v", err)
	}
	if got := stateOf(session); got != (AccountState{TOTPEnabled: true, PasswordChangeRequired: true}) {
		t.Fatalf("a marked user reads %+v, want both true", got)
	}

	if _, err := validator.AccountState(httptest.NewRequest(http.MethodGet, "/api/me", nil)); !errors.Is(err, ErrNoSession) {
		t.Fatalf("no cookie: err = %v, want ErrNoSession", err)
	}
}
