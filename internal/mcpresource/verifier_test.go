package mcpresource

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jwk"
	"github.com/lestrrat-go/jwx/v4/jwt"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const testScope = "mcp:tools"

type authFixture struct {
	issuer  string
	private jwk.Key
	server  *httptest.Server
	calls   atomic.Int32
}

func newAuthFixture(t *testing.T) *authFixture {
	t.Helper()
	return newAuthFixtureFor(t, "https://issuer.example")
}

// newAuthFixtureFor builds an authorization server with its OWN signing key, so a
// test can hold two issuers at once and check that neither one's keys validate the
// other's tokens.
func newAuthFixtureFor(t *testing.T, issuer string) *authFixture {
	t.Helper()
	_, privateRaw, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	private, err := jwk.Import[jwk.Key](privateRaw)
	if err != nil {
		t.Fatal(err)
	}
	if err := private.Set(jwk.KeyIDKey, "test-key"); err != nil {
		t.Fatal(err)
	}
	if err := private.Set(jwk.AlgorithmKey, jwa.EdDSA()); err != nil {
		t.Fatal(err)
	}
	public, err := private.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	set := jwk.NewSet()
	if err := set.AddKey(public); err != nil {
		t.Fatal(err)
	}
	fixture := &authFixture{issuer: issuer, private: private}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fixture.calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(set)
	}))
	t.Cleanup(server.Close)
	fixture.server = server
	return fixture
}

func (f *authFixture) token(t *testing.T, audience, identity, scope string, expires time.Time) string {
	t.Helper()
	return f.tokenIssuedAs(t, f.issuer, audience, identity, scope, expires)
}

// tokenIssuedAs signs with THIS fixture's key while claiming an arbitrary issuer, which
// is how a test forges the one thing the unverified issuer peek must not buy.
func (f *authFixture) tokenIssuedAs(t *testing.T, issuer, audience, identity, scope string, expires time.Time) string {
	t.Helper()
	return f.sign(t, map[string]any{
		"iss": issuer, "aud": audience, "sub": identity,
		"scope": scope, "exp": expires,
	})
}

func (f *authFixture) sign(t *testing.T, claims map[string]any) string {
	t.Helper()
	token := jwt.New()
	for name, value := range claims {
		if err := token.Set(name, value); err != nil {
			t.Fatal(err)
		}
	}
	signed, err := jwt.Sign(token, jwt.WithKey(jwa.EdDSA(), f.private))
	if err != nil {
		t.Fatal(err)
	}
	return string(signed)
}

func TestOAuthMiddlewareRequiresAudienceBoundBearer(t *testing.T) {
	fixture := newAuthFixture(t)
	const resource = "http://memory.example/mcp/"
	const identity = "00000000-0000-0000-0000-000000000001"
	config := Config{
		Issuers:  []Issuer{{Name: fixture.issuer, JWKSURL: fixture.server.URL}},
		Resource: resource, Scope: testScope,
	}
	verifier := NewVerifier(config, fixture.server.Client())
	valid := fixture.token(t, resource, identity, testScope, time.Now().Add(time.Hour))
	wrongAudience := fixture.token(t, "http://foreign.example/mcp/", identity, testScope, time.Now().Add(time.Hour))
	expired := fixture.token(t, resource, identity, testScope, time.Now().Add(-time.Minute))

	seenIdentity := ""
	handler := Handler(config, verifier.Verify, 1<<20, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenIdentity = auth.TokenInfoFromContext(r.Context()).UserID
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		name, token string
		status      int
	}{
		{name: "missing", status: http.StatusUnauthorized},
		{name: "wrong audience", token: wrongAudience, status: http.StatusUnauthorized},
		{name: "expired", token: expired, status: http.StatusUnauthorized},
		{name: "valid", token: valid, status: http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, resource, nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.status == http.StatusUnauthorized {
				challenge := rec.Header().Get("WWW-Authenticate")
				if !strings.Contains(challenge, "resource_metadata=\"http://memory.example/.well-known/oauth-protected-resource/mcp/\"") {
					t.Fatalf("WWW-Authenticate = %q", challenge)
				}
			}
		})
	}
	if seenIdentity != identity {
		t.Fatalf("verified identity = %q, want %q", seenIdentity, identity)
	}
}

func TestProtectedResourceMetadataUsesConfiguredOAuthContract(t *testing.T) {
	config := Config{
		Issuers:  []Issuer{{Name: "https://issuer.example"}},
		Resource: "https://memory.example/mcp/", Scope: "memory:tools",
	}
	req := httptest.NewRequest(http.MethodGet, "http://memory.example/.well-known/oauth-protected-resource/mcp/", nil)
	rec := httptest.NewRecorder()
	protectedResourceMetadata(config).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var metadata oauthex.ProtectedResourceMetadata
	if err := json.NewDecoder(rec.Body).Decode(&metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.Resource != config.Resource {
		t.Fatalf("resource = %q", metadata.Resource)
	}
	if len(metadata.AuthorizationServers) != 1 || metadata.AuthorizationServers[0] != config.homeIssuer().Name {
		t.Fatalf("authorization servers = %#v", metadata.AuthorizationServers)
	}
}

func TestVerifierCachesJWKS(t *testing.T) {
	fixture := newAuthFixture(t)
	const resource = "http://memory.example/mcp/"
	config := Config{
		Issuers:  []Issuer{{Name: fixture.issuer, JWKSURL: fixture.server.URL}},
		Resource: resource, Scope: testScope,
	}
	verifier := NewVerifier(config, fixture.server.Client())
	raw := fixture.token(t, resource, "tenant", testScope, time.Now().Add(time.Hour))
	req := httptest.NewRequest(http.MethodPost, resource, nil)
	for range 2 {
		if _, err := verifier.Verify(context.Background(), raw, req); err != nil {
			t.Fatal(err)
		}
	}
	if got := fixture.calls.Load(); got != 1 {
		t.Fatalf("JWKS requests = %d, want 1 cached fetch", got)
	}
}

func TestAudienceAcceptedMatchesAnyConfiguredName(t *testing.T) {
	accepted := []string{"http://127.0.0.1:8096/mcp/", "http://aura-arcadedb-mcp:8096/mcp/"}
	for name, audience := range map[string][]string{
		"host client token":    {"http://127.0.0.1:8096/mcp/"},
		"in-container grant":   {"http://aura-arcadedb-mcp:8096/mcp/"},
		"multi-audience token": {"http://elsewhere/mcp/", "http://127.0.0.1:8096/mcp/"},
	} {
		if !audienceAccepted(audience, accepted) {
			t.Fatalf("%s: audience %v must be accepted", name, audience)
		}
	}
}

// The security direction: widening to two names must not widen to ANY name, and a
// bearer bound to nothing is replayable against every resource trusting this issuer.
func TestAudienceRejectsForeignAndEmpty(t *testing.T) {
	accepted := []string{"http://127.0.0.1:8096/mcp/", "http://aura-arcadedb-mcp:8096/mcp/"}
	for name, audience := range map[string][]string{
		"foreign resource": {"http://evil.example/mcp/"},
		"no audience":      nil,
		"empty audience":   {},
		"near miss port":   {"http://127.0.0.1:9096/mcp/"},
		"near miss path":   {"http://127.0.0.1:8096/mcp"},
	} {
		if audienceAccepted(audience, accepted) {
			t.Fatalf("%s: audience %v must be rejected", name, audience)
		}
	}
}
