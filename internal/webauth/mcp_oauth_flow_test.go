package webauth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	authulamodels "github.com/Authula/authula/models"
	jwtservices "github.com/Authula/authula/plugins/jwt/services"
	jwtoptions "github.com/Authula/authula/plugins/jwt/types"
	"github.com/lestrrat-go/jwx/v4/jwk"

	"github.com/chetto1983/aura/internal/mcp"
)

const (
	flowCookie   = "rawtoken"
	flowRedirect = "http://127.0.0.1:5000/cb"
)

var errDown = errors.New("database down")

// flowServer is the OAuth server over the real token service and Authula's real refresh rotation,
// with one person signed in under flowCookie. Only the database behind them is in memory.
func flowServer(t *testing.T) (*OAuthServer, *mcpTokenService) {
	t.Helper()
	service := newTestMCPTokenService(t, time.Hour)
	refresher := jwtservices.NewRefreshTokenService(slog.New(slog.DiscardHandler), nil, &liveSession{}, service,
		&memoryRefreshStore{records: map[string]*jwtoptions.RefreshToken{}}, 0, service.accessTTL, service.refreshTTL)
	validator := validatorWith(fakeSession{byToken: map[string]*authulamodels.Session{
		"h:" + flowCookie: {ID: testSession, UserID: testLoginUser, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)},
	}}, fakeResolver{byUser: map[string]string{testLoginUser: testMCPSubject}})
	server, err := newOAuthServer("https://aura.example.test/",
		&mcpTokenPlugin{jwt: service, refresh: refresher, keys: service.jwks},
		validator, profileLookup(map[string]MCPProfile{testMCPSubject: {Email: "ada@example.test"}}, nil))
	if err != nil {
		t.Fatal(err)
	}
	return server, service
}

func serve(handler http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func authorizeQuery(verifier string) url.Values {
	return url.Values{
		"response_type": {"code"}, "client_id": {mcpOAuthClientID}, "redirect_uri": {flowRedirect},
		"resource": {testMCPResource}, "scope": {mcp.AuraOAuthToolsScope}, "state": {"state-1"},
		"code_challenge": {s256(verifier)}, "code_challenge_method": {"S256"},
	}
}

func authorize(server *OAuthServer, query url.Values, cookie string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+query.Encode(), nil)
	if cookie != "" {
		request.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookie})
	}
	return serve(http.HandlerFunc(server.AuthorizationHandler), request)
}

func authorizedCode(t *testing.T, server *OAuthServer, verifier string) string {
	t.Helper()
	rec := authorize(server, authorizeQuery(verifier), flowCookie)
	if rec.Code != http.StatusFound {
		t.Fatalf("authorize = %d %s, want a redirect", rec.Code, rec.Body)
	}
	target, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	answer := target.Query()
	if !strings.HasPrefix(target.String(), flowRedirect+"?") || answer.Get("state") != "state-1" ||
		answer.Get("iss") != mcp.AuraAuthorizationServerIssuer || answer.Get("code") == "" {
		t.Fatalf("redirect = %s, want the callback with code, state and iss", target)
	}
	return answer.Get("code")
}

func codeForm(code, verifier string) url.Values {
	return url.Values{
		"grant_type": {"authorization_code"}, "client_id": {mcpOAuthClientID}, "code": {code},
		"redirect_uri": {flowRedirect}, "code_verifier": {verifier},
	}
}

func refreshForm(token string) url.Values {
	return url.Values{"grant_type": {"refresh_token"}, "client_id": {mcpOAuthClientID}, "refresh_token": {token}}
}

func postToken(server *OAuthServer, form url.Values) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return serve(http.HandlerFunc(server.TokenHandler), request)
}

type tokenAnswer struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
}

func grantedTokens(t *testing.T, rec *httptest.ResponseRecorder) tokenAnswer {
	t.Helper()
	var answer tokenAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("token = %d %s (%v), want a grant", rec.Code, rec.Body, err)
	}
	if answer.TokenType != "Bearer" || answer.ExpiresIn != 900 || answer.Scope != mcp.AuraOAuthToolsScope ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("grant = %d s, scope %q, type %q, cache %q", answer.ExpiresIn, answer.Scope, answer.TokenType,
			rec.Header().Get("Cache-Control"))
	}
	return answer
}

func assertOAuthError(t *testing.T, name string, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var answer map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || rec.Code != status || answer["error"] != code {
		t.Errorf("%s: %d %s, want %d %s", name, rec.Code, rec.Body, status, code)
	}
}

// What an outside MCP client does, end to end: the signed-in browser's redirect, the code, the
// tokens, a refresh. A code and a refresh token each work once.
func TestOAuthClientSignsInAndRefreshes(t *testing.T) {
	server, service := flowServer(t)
	verifier := strings.Repeat("v", 43)
	code := authorizedCode(t, server, verifier)

	first := grantedTokens(t, postToken(server, codeForm(code, verifier)))
	assertMCPContract(t, verifiedClaims(t, service, first.AccessToken), "access_token")
	assertOAuthError(t, "a code used twice", postToken(server, codeForm(code, verifier)), http.StatusBadRequest, "invalid_grant")

	second := grantedTokens(t, postToken(server, refreshForm(first.RefreshToken)))
	assertMCPContract(t, verifiedClaims(t, service, second.AccessToken), "access_token")
	if second.RefreshToken == first.RefreshToken {
		t.Error("the refresh token was not rotated")
	}
	assertOAuthError(t, "a refresh token used twice", postToken(server, refreshForm(first.RefreshToken)),
		http.StatusBadRequest, "invalid_grant")
}

func TestOAuthAuthorizationRefusals(t *testing.T) {
	server, _ := flowServer(t)
	for name, change := range map[string][2]string{
		"implicit flow":     {"response_type", "token"},
		"another client":    {"client_id", "someone"},
		"plain challenge":   {"code_challenge_method", "plain"},
		"no challenge":      {"code_challenge", ""},
		"unknown scope":     {"scope", mcp.AuraOAuthToolsScope + " admin"},
		"foreign callback":  {"redirect_uri", "https://evil.example.test/cb"},
		"foreign resource":  {"resource", "http://evil.example.test:8096/mcp"},
		"resource by https": {"resource", "https://127.0.0.1:8096/mcp"},
	} {
		query := authorizeQuery(strings.Repeat("v", 43))
		query.Set(change[0], change[1])
		rec := authorize(server, query, flowCookie)
		assertOAuthError(t, name, rec, http.StatusBadRequest, "invalid_request")
		if location := rec.Header().Get("Location"); location != "" {
			t.Errorf("%s: refused, yet it redirects to %s", name, location)
		}
	}
	for name, cookie := range map[string]string{"nobody signed in": "", "an unknown session": "stolen"} {
		if rec := authorize(server, authorizeQuery(strings.Repeat("v", 43)), cookie); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, rec.Code)
		}
	}
	if len(server.codes) != 0 {
		t.Errorf("refused requests left %d codes", len(server.codes))
	}
}

// A wrong exchange burns the code: whoever intercepted it cannot try verifiers one after another.
func TestOAuthWrongExchangeBurnsTheCode(t *testing.T) {
	verifier := strings.Repeat("v", 43)
	for name, change := range map[string][2]string{
		"another verifier":     {"code_verifier", strings.Repeat("w", 43)},
		"a verifier too short": {"code_verifier", "v"},
		"a verifier too long":  {"code_verifier", strings.Repeat("v", 129)},
		"another callback":     {"redirect_uri", "http://127.0.0.1:5001/cb"},
	} {
		server, _ := flowServer(t)
		code := authorizedCode(t, server, verifier)
		form := codeForm(code, verifier)
		form.Set(change[0], change[1])
		assertOAuthError(t, name, postToken(server, form), http.StatusBadRequest, "invalid_grant")
		assertOAuthError(t, name+", then the right one", postToken(server, codeForm(code, verifier)),
			http.StatusBadRequest, "invalid_grant")
	}
}

func TestOAuthCodeExpires(t *testing.T) {
	server, _ := flowServer(t)
	verifier := strings.Repeat("v", 43)
	code := authorizedCode(t, server, verifier)
	server.now = func() time.Time { return time.Now().Add(mcpOAuthCodeTTL + time.Second) }
	assertOAuthError(t, "an expired code", postToken(server, codeForm(code, verifier)), http.StatusBadRequest, "invalid_grant")

	server.storeCode("abandoned", oauthAuthorizationCode{expiresAt: time.Now()})
	server.storeCode("fresh", oauthAuthorizationCode{expiresAt: server.now().Add(time.Minute)})
	if _, kept := server.codes["abandoned"]; kept || len(server.codes) != 1 {
		t.Errorf("%d codes kept, want the expired one dropped", len(server.codes))
	}
}

func TestOAuthTokenRefusals(t *testing.T) {
	server, service := flowServer(t)
	key, err := service.signingKey(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := signMCPToken(key, nil, map[string]any{"iss": mcp.AuraAuthorizationServerIssuer, "client_id": "someone"},
		jwtoptions.JWTTokenTypeRefresh, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	assertOAuthError(t, "another client", postToken(server, url.Values{"grant_type": {"refresh_token"}, "client_id": {"someone"}}),
		http.StatusBadRequest, "invalid_request")
	assertOAuthError(t, "a password grant", postToken(server, url.Values{"grant_type": {"password"}, "client_id": {mcpOAuthClientID}}),
		http.StatusBadRequest, "unsupported_grant_type")
	assertOAuthError(t, "not a token", postToken(server, refreshForm("garbage")), http.StatusBadRequest, "invalid_grant")
	assertOAuthError(t, "another client's token", postToken(server, refreshForm(foreign)), http.StatusBadRequest, "invalid_grant")
	assertOAuthError(t, "a body over the limit", postToken(server, refreshForm(strings.Repeat("a", mcpOAuthBodyLimit))),
		http.StatusBadRequest, "invalid_request")
}

type failingKeys struct{ jwtservices.CacheService }

func (failingKeys) GetJWKSWithFallback(context.Context) (jwk.Set, error) { return nil, errDown }

// A database that is down is an outage, not a wrong credential: the client retries instead of asking
// the person to sign in again.
func TestOAuthAnswersUnavailableWhenAuraCannotServe(t *testing.T) {
	verifier := strings.Repeat("v", 43)
	for name, breakServer := range map[string]func(*OAuthServer){
		"profile":       func(s *OAuthServer) { s.profiles = profileLookup(nil, errDown) },
		"signing":       func(s *OAuthServer) { s.tokens.jwt = &stubIssuer{err: errDown} },
		"refresh store": func(s *OAuthServer) { s.tokens.refresh = &refusingRefreshStore{} },
	} {
		server, _ := flowServer(t)
		code := authorizedCode(t, server, verifier)
		breakServer(server)
		assertOAuthError(t, name, postToken(server, codeForm(code, verifier)), http.StatusServiceUnavailable, "temporarily_unavailable")
	}

	server, _ := flowServer(t)
	server.tokens.keys = failingKeys{}
	rec := serve(http.HandlerFunc(server.JWKSHandler), httptest.NewRequest(http.MethodGet, "/oauth/jwks", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("jwks = %d, want 503", rec.Code)
	}
}
