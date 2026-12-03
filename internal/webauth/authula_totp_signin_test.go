//go:build db_integration

// A user who enrolled TOTP must give the authenticator code at sign-in. Measured
// 2026-12-02 on the lab VM: the password alone answered 200 with a session cookie,
// because Authula runs its totp.intercept hook only on the routes mapped to it.
//
//	go test -tags db_integration ./internal/webauth -run TestAuthulaSignIn -count=1 -p 1

package webauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	authulamodels "github.com/Authula/authula/models"
	totpconstants "github.com/Authula/authula/plugins/totp/constants"
	totpservices "github.com/Authula/authula/plugins/totp/services"
)

const signInCSRFToken = "totp-sign-in-test-csrf-token"

func TestAuthulaSignInAsksTOTPWhenEnrolled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	provider, _, _ := newMultiUserProvider(t, ctx)
	handler := provider.Handler()
	email, password := enrollPasswordUser(t, ctx, provider, "totp")

	first := serve(handler, cockpitAuthPost("/auth/email-password/sign-in", signInBody(email, password)))
	session := requireSetCookie(t, first, SessionCookieName)
	secret := enrollTOTP(t, handler, session)

	signIn := serve(handler, cockpitAuthPost("/auth/email-password/sign-in", signInBody(email, password)))
	if signIn.Code != http.StatusOK {
		t.Fatalf("sign-in of a TOTP user answered %d %s, want 200", signIn.Code, strings.TrimSpace(signIn.Body.String()))
	}
	var redirect map[string]any
	if err := json.Unmarshal(signIn.Body.Bytes(), &redirect); err != nil {
		t.Fatalf("decode sign-in body %q: %v", signIn.Body.String(), err)
	}
	if redirect["totp_redirect"] != true {
		t.Fatalf("sign-in of a TOTP user answered %s, want totp_redirect: true", strings.TrimSpace(signIn.Body.String()))
	}
	if _, ok := redirect["session"]; ok {
		t.Errorf("the TOTP redirect carries a session: %s", signIn.Body.String())
	}
	if setsCookie(signIn, SessionCookieName) {
		t.Fatalf("the TOTP redirect set %s; Set-Cookie: %q", SessionCookieName, signIn.Header().Values("Set-Cookie"))
	}
	pending := requireSetCookie(t, signIn, totpconstants.CookieTOTPPending)

	verify := serve(handler, cockpitTOTPVerify(pending, totpCode(t, secret, time.Now().Add(30*time.Second))))
	if verify.Code != http.StatusOK {
		t.Fatalf("/totp/verify after the redirect answered %d %s, want 200", verify.Code, strings.TrimSpace(verify.Body.String()))
	}
	requireSetCookie(t, verify, SessionCookieName)

	wrong := serve(handler, cockpitAuthPost("/auth/email-password/sign-in", signInBody(email, "not-the-password")))
	if wrong.Code != http.StatusUnauthorized {
		t.Errorf("a wrong password for a TOTP user answered %d %s, want 401", wrong.Code, strings.TrimSpace(wrong.Body.String()))
	}
	if setsCookie(wrong, totpconstants.CookieTOTPPending) || setsCookie(wrong, SessionCookieName) {
		t.Errorf("a wrong password set a cookie; Set-Cookie: %q", wrong.Header().Values("Set-Cookie"))
	}
}

func TestAuthulaSignInWithoutTOTPGetsASession(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	provider, _, _ := newMultiUserProvider(t, ctx)
	email, password := enrollPasswordUser(t, ctx, provider, "nototp")

	signIn := serve(provider.Handler(), cockpitAuthPost("/auth/email-password/sign-in", signInBody(email, password)))

	if signIn.Code != http.StatusOK {
		t.Fatalf("sign-in answered %d %s, want 200", signIn.Code, strings.TrimSpace(signIn.Body.String()))
	}
	if strings.Contains(signIn.Body.String(), "totp_redirect") {
		t.Errorf("a user without TOTP was redirected: %s", signIn.Body.String())
	}
	requireSetCookie(t, signIn, SessionCookieName)
}

// enrollPasswordUser gives an enrolled user an email-password account, the way the
// onboarding path does (cmd/aura/serve_onboarding.go), and returns its credentials.
func enrollPasswordUser(t *testing.T, ctx context.Context, provider *Provider, suffix string) (email, password string) {
	t.Helper()
	core := provider.CoreServices()
	user, err := core.UserService.GetByID(ctx, enrollUser(t, ctx, provider, suffix))
	if err != nil || user == nil {
		t.Fatalf("read the enrolled user: %v", err)
	}
	password = "correct-horse-" + suffix
	hash, err := core.PasswordService.Hash(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if _, err := core.AccountService.Create(ctx, user.ID, user.Email, authulamodels.AuthProviderEmail.String(), &hash); err != nil {
		t.Fatalf("create password account: %v", err)
	}
	return user.Email, password
}

// enrollTOTP enables TOTP for the signed-in user and confirms it with a current code, as
// the cockpit's security page does, and returns the base32 secret.
func enrollTOTP(t *testing.T, handler http.Handler, session *http.Cookie) string {
	t.Helper()
	secret, pending := enableTOTP(t, handler, session)
	confirm := serve(handler, cockpitTOTPVerify(pending, totpCode(t, secret, time.Now())))
	if confirm.Code != http.StatusOK {
		t.Fatalf("/totp/verify at enrolment answered %d %s, want 200", confirm.Code, strings.TrimSpace(confirm.Body.String()))
	}
	return secret
}

// enableTOTP starts an enrolment and returns its base32 secret and the pending cookie.
func enableTOTP(t *testing.T, handler http.Handler, session *http.Cookie) (string, *http.Cookie) {
	t.Helper()
	enableReq := cockpitAuthPost("/auth/totp/enable", "{}")
	enableReq.AddCookie(session)
	enable := serve(handler, enableReq)
	if enable.Code != http.StatusOK {
		t.Fatalf("/totp/enable answered %d %s, want 200", enable.Code, strings.TrimSpace(enable.Body.String()))
	}
	var body struct {
		TotpURI string `json:"totp_uri"`
	}
	if err := json.Unmarshal(enable.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode /totp/enable body: %v", err)
	}
	uri, err := url.Parse(body.TotpURI)
	if err != nil || uri.Query().Get("secret") == "" {
		t.Fatalf("/totp/enable returned no secret in %q (err %v)", body.TotpURI, err)
	}
	return uri.Query().Get("secret"), requireSetCookie(t, enable, totpconstants.CookieTOTPPending)
}

func signInBody(email, password string) string {
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	return string(body)
}

// cockpitAuthPost is a state-changing request as the cockpit sends it: JSON, from a trusted
// origin, with the double-submit CSRF pair and no other cookie.
func cockpitAuthPost(path, body string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://127.0.0.1:9080")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set(CSRFHeaderName, signInCSRFToken)
	req.AddCookie(&http.Cookie{Name: CSRFCookieName, Value: signInCSRFToken})
	return req
}

func cockpitTOTPVerify(pending *http.Cookie, code string) *http.Request {
	body, _ := json.Marshal(map[string]any{"code": code, "trust_device": false})
	req := cockpitAuthPost("/auth/totp/verify", string(body))
	req.AddCookie(pending)
	return req
}

// totpCode uses Authula's own RFC 6238 generator (SHA-1, 6 digits, 30 s), which its
// verifier accepts one step either side of now.
func totpCode(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	code, err := totpservices.NewTOTPService(6, 30).GenerateCode(secret, at)
	if err != nil {
		t.Fatalf("generate TOTP code: %v", err)
	}
	return code
}

func serve(handler http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func setsCookie(rec *httptest.ResponseRecorder, name string) bool {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name && c.Value != "" {
			return true
		}
	}
	return false
}

func requireSetCookie(t *testing.T, rec *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == name && c.Value != "" {
			return &http.Cookie{Name: c.Name, Value: c.Value}
		}
	}
	t.Fatalf("response set no %s cookie; Set-Cookie: %q", name, rec.Header().Values("Set-Cookie"))
	return nil
}
