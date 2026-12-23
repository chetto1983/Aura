//go:build db_integration

// Authula answers 401 with the raw error for any failure of a sign-in, so a stopped database
// told the person their password was wrong and handed the error to an anonymous client.
//
//	go test -tags db_integration ./internal/webauth -run TestAuthulaSignIn -count=1 -p 1

package webauth

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAuthulaSignInAnswersAnUnknownAddressLikeAWrongPassword(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	provider, _, _ := newMultiUserProvider(t, ctx)
	email, _ := enrollPasswordUser(t, ctx, provider, "known")
	logged := captureSlog(t)

	wrong := serve(provider.Handler(), cockpitAuthPost(testSignInPath, signInBody(email, "not-the-password")))
	unknown := serve(provider.Handler(), cockpitAuthPost(testSignInPath, signInBody("nobody@aura.local", "not-the-password")))

	if wrong.Code != http.StatusUnauthorized || unknown.Code != wrong.Code || unknown.Body.String() != wrong.Body.String() {
		t.Errorf("a wrong password answered %d %s and an unknown address %d %s, want the same 401",
			wrong.Code, wrong.Body.String(), unknown.Code, unknown.Body.String())
	}
	if w, u := wrong.Header().Values("Set-Cookie"), unknown.Header().Values("Set-Cookie"); len(w) != 0 || len(u) != 0 {
		t.Errorf("a refused sign-in set cookies: %q for a wrong password, %q for an unknown address", w, u)
	}
	if logged.Len() != 0 {
		t.Errorf("a refused sign-in logged %q, want nothing", logged.String())
	}
}

func TestAuthulaSignInSaysUnavailableWhenTheDatabaseIsGone(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	// Two providers on one database: the enrolled user must still be deleted after the test.
	provider, _, _ := newMultiUserProvider(t, ctx)
	stopped, _, _ := newMultiUserProvider(t, ctx)
	email, password := enrollPasswordUser(t, ctx, provider, "outage")
	if err := stopped.auth.DB().(interface{ Close() error }).Close(); err != nil {
		t.Fatalf("close the database: %v", err)
	}
	logged := captureSlog(t)

	refused := serve(stopped.Handler(), cockpitAuthPost(testSignInPath, signInBody(email, password)))

	if refused.Code != http.StatusServiceUnavailable || refused.Body.String() != unavailableBody {
		t.Errorf("sign-in without a database answered %d %s, want 503 %s", refused.Code, refused.Body.String(), unavailableBody)
	}
	if cookies := refused.Header().Values("Set-Cookie"); len(cookies) != 0 {
		t.Errorf("sign-in without a database set cookies: %q", cookies)
	}
	if !strings.Contains(logged.String(), "database is closed") || strings.Contains(logged.String(), email) {
		t.Errorf("log = %q, want the database error and not the address", logged.String())
	}

	entered := serve(provider.Handler(), cockpitAuthPost(testSignInPath, signInBody(email, password)))
	if entered.Code != http.StatusOK {
		t.Fatalf("the same password with a database answered %d %s, want 200", entered.Code, entered.Body.String())
	}
	requireSetCookie(t, entered, SessionCookieName)
}
