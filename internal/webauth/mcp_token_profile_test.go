package webauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	jwtoptions "github.com/Authula/authula/plugins/jwt/types"
)

const (
	profileIdentity = "b130c94d-a213-463a-a797-ec124104363a"
	profileResource = "http://aura-crm:8080/mcp"
)

func profileLookup(profiles map[string]MCPProfile, err error) MCPProfileLookup {
	return func(_ context.Context, identityID string) (MCPProfile, error) {
		return profiles[identityID], err
	}
}

type acceptingRefreshStore struct{}

func (acceptingRefreshStore) RefreshTokens(context.Context, string) (*jwtoptions.RefreshTokenResponse, error) {
	return nil, errors.New("not used")
}

func (acceptingRefreshStore) StoreInitialRefreshToken(context.Context, string, string, time.Time) error {
	return nil
}

// Every path that mints an Aura MCP token carries the identity's email and name: Relaticle signs the
// person in by them and names each record's writer (spec 2026-12-05 §2). The self-issued grant and the
// browser's code exchange are the two paths; the claim shape is one function, so they cannot differ.
func TestMCPTokenClaimsCarryIdentityProfile(t *testing.T) {
	profiles := profileLookup(map[string]MCPProfile{profileIdentity: {Email: "ada@example.test", Name: "Ada Lovelace"}}, nil)

	jwtStub := &stubIssuer{}
	server := &OAuthServer{tokens: &mcpTokenPlugin{jwt: jwtStub, refresh: &refusingRefreshStore{}}, profiles: profiles, now: time.Now}
	if _, err := server.IssueFirstPartyToken(t.Context(), profileResource, profileIdentity); err != nil {
		t.Fatal(err)
	}
	assertProfileClaims(t, "first-party", jwtStub.claims, "ada@example.test", "Ada Lovelace")

	exchanged := &stubIssuer{}
	server = &OAuthServer{
		tokens: &mcpTokenPlugin{jwt: exchanged, refresh: acceptingRefreshStore{}}, profiles: profiles,
		codes: map[string]oauthAuthorizationCode{}, now: time.Now,
	}
	verifier := strings.Repeat("v", 43)
	server.storeCode("code-1", oauthAuthorizationCode{
		identityID: profileIdentity, userID: "user-1", sessionID: "session-1", clientID: mcpOAuthClientID,
		redirectURI: "http://127.0.0.1:5000/cb", resource: profileResource, scope: "mcp:tools",
		codeChallenge: s256(verifier), expiresAt: time.Now().Add(time.Minute),
	})
	form := url.Values{
		"grant_type": {"authorization_code"}, "client_id": {mcpOAuthClientID}, "code": {"code-1"},
		"redirect_uri": {"http://127.0.0.1:5000/cb"}, "code_verifier": {verifier},
	}
	request := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	server.TokenHandler(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("code exchange = %d %s", recorder.Code, recorder.Body)
	}
	assertProfileClaims(t, "code exchange", exchanged.claims, "ada@example.test", "Ada Lovelace")
}

// A person with no display name is named by the email; an identity that is not a person (a service or a
// channel) has no profile, so its tokens carry neither claim and Relaticle refuses them.
func TestMCPTokenClaimsProfileEdges(t *testing.T) {
	if claims := mcpTokenClaims(profileResource, "mcp:tools", profileIdentity, MCPProfile{Email: "ada@example.test"}); claims[mcpNameClaim] != "ada@example.test" {
		t.Errorf("name = %#v, want the email", claims[mcpNameClaim])
	}
	claims := mcpTokenClaims(profileResource, "mcp:tools", profileIdentity, MCPProfile{})
	if _, ok := claims[mcpEmailClaim]; ok {
		t.Errorf("a profile without email minted claims %#v", claims)
	}
	if _, ok := claims[mcpNameClaim]; ok {
		t.Errorf("a profile without email minted claims %#v", claims)
	}
}

// A profile that cannot be read mints no token: a token without the email would be one Relaticle refuses,
// diagnosed as an authentication fault it is not.
func TestIssueFirstPartyTokenFailsWhenTheProfileCannotBeRead(t *testing.T) {
	jwtStub := &stubIssuer{}
	server := &OAuthServer{
		tokens:   &mcpTokenPlugin{jwt: jwtStub, refresh: &refusingRefreshStore{}},
		profiles: profileLookup(nil, errors.New("database down")), now: time.Now,
	}
	if _, err := server.IssueFirstPartyToken(t.Context(), profileResource, profileIdentity); err == nil {
		t.Fatal("a token was minted without the identity's profile")
	}
	if jwtStub.claims != nil {
		t.Fatalf("signed claims %#v", jwtStub.claims)
	}
}

func assertProfileClaims(t *testing.T, path string, claims map[string]any, email, name string) {
	t.Helper()
	if claims[mcpEmailClaim] != email || claims[mcpNameClaim] != name {
		t.Errorf("%s: email %#v name %#v, want %q and %q", path, claims[mcpEmailClaim], claims[mcpNameClaim], email, name)
	}
}

func s256(verifier string) string {
	digest := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

func (acceptingRefreshStore) CleanupExpiredTokens(context.Context) error { return nil }

func (acceptingRefreshStore) RevokeRefreshToken(context.Context, string) error {
	return errors.New("not used")
}
