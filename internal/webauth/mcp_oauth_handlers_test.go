package webauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/mcp"
)

func TestRegistrationHandlerUsesRFC7591NumericTimestamps(t *testing.T) {
	issuedAt := time.Unix(1_788_303_600, 0).UTC()
	server := &OAuthServer{now: func() time.Time { return issuedAt }}
	body := `{"redirect_uris":["http://127.0.0.1:9080/api/governance/mcp/authorization/callback"],"token_endpoint_auth_method":"none","admin":true}`
	req := httptest.NewRequest(http.MethodPost, "/oauth/register", strings.NewReader(body))
	rec := httptest.NewRecorder()

	server.RegistrationHandler(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode registration response: %v", err)
	}
	if got := response["client_id_issued_at"]; got != float64(issuedAt.Unix()) {
		t.Errorf("client_id_issued_at = %#v, want Unix timestamp %d", got, issuedAt.Unix())
	}
	// RFC 7591 §2: a server ignores the metadata it does not know, and answers with what it registered.
	if _, exists := response["admin"]; exists {
		t.Error("unknown metadata was registered")
	}
	if _, exists := response["client_secret_expires_at"]; exists {
		t.Error("public client response must omit client_secret_expires_at")
	}
}

func TestOAuthRedirectsRejectNonHTTPAndUserinfoCallbacks(t *testing.T) {
	server := &OAuthServer{}
	for _, raw := range []string{
		"javascript://localhost/api/governance/mcp/authorization/callback",
		"http://operator@127.0.0.1:9080/api/governance/mcp/authorization/callback",
		" http://127.0.0.1:9080/api/governance/mcp/authorization/callback",
	} {
		if server.redirectAllowed(raw) {
			t.Errorf("redirectAllowed(%q) = true, want false", raw)
		}
	}
}

func TestRegistrationRefusesWhatIsNotAPublicClientOfAura(t *testing.T) {
	server := &OAuthServer{publicURL: "https://aura.example.test", now: time.Now}
	for name, tc := range map[string]struct{ body, code string }{
		"not JSON":              {`{`, "invalid_client_metadata"},
		"no callback":           {`{"redirect_uris":[],"token_endpoint_auth_method":"none"}`, "invalid_client_metadata"},
		"a client secret":       {`{"redirect_uris":["http://127.0.0.1:5000/cb"],"token_endpoint_auth_method":"client_secret_basic"}`, "invalid_client_metadata"},
		"one callback too many": {`{"redirect_uris":["http://127.0.0.1:5000/cb","https://evil.example.test/cb"],"token_endpoint_auth_method":"none"}`, "invalid_redirect_uri"},
	} {
		rec := serve(http.HandlerFunc(server.RegistrationHandler),
			httptest.NewRequest(http.MethodPost, "/oauth/register", strings.NewReader(tc.body)))
		assertOAuthError(t, name, rec, http.StatusBadRequest, tc.code)
	}
}

func TestOAuthEndpointsRefuseTheWrongMethod(t *testing.T) {
	server, _ := flowServer(t)
	for path, tc := range map[string]struct {
		handler http.HandlerFunc
		wrong   string
	}{
		"metadata":  {server.MetadataHandler, http.MethodPost},
		"jwks":      {server.JWKSHandler, http.MethodPost},
		"authorize": {server.AuthorizationHandler, http.MethodPost},
		"register":  {server.RegistrationHandler, http.MethodGet},
		"token":     {server.TokenHandler, http.MethodGet},
	} {
		if rec := serve(tc.handler, httptest.NewRequest(tc.wrong, "/oauth/"+path, nil)); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d, want 405", tc.wrong, path, rec.Code)
		}
	}
}

// The browser's address is the public one, and the containers reach the token endpoint by the name they
// asked for: from inside the stack 127.0.0.1 is the caller itself.
func TestMetadataNamesEndpointsTheCallerCanReach(t *testing.T) {
	server, _ := flowServer(t)
	for host, base := range map[string]string{"aura:9080": "http://aura:9080", "127.0.0.1:9080": mcp.AuraAuthorizationServerIssuer} {
		request := httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil)
		request.Host = host
		var meta map[string]any
		if err := json.Unmarshal(serve(http.HandlerFunc(server.MetadataHandler), request).Body.Bytes(), &meta); err != nil {
			t.Fatal(err)
		}
		if meta["issuer"] != mcp.AuraAuthorizationServerIssuer ||
			meta["authorization_endpoint"] != "https://aura.example.test/oauth/authorize" ||
			meta["token_endpoint"] != base+"/oauth/token" || meta["jwks_uri"] != base+"/oauth/jwks" {
			t.Errorf("%s: metadata = %v", host, meta)
		}
	}
	local := &OAuthServer{}
	if got := local.authorizationEndpoint(); got != mcp.AuraAuthorizationServerIssuer+"/oauth/authorize" {
		t.Errorf("without a public URL the browser is sent to %s", got)
	}
}

func TestJWKSPublishesNoPrivateKey(t *testing.T) {
	server, _ := flowServer(t)
	rec := serve(http.HandlerFunc(server.JWKSHandler), httptest.NewRequest(http.MethodGet, "/oauth/jwks", nil))
	var set struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &set); err != nil || len(set.Keys) != 1 {
		t.Fatalf("jwks = %d %s (%v)", rec.Code, rec.Body, err)
	}
	if set.Keys[0]["kid"] != "fixture-key" || set.Keys[0]["x"] == nil || set.Keys[0]["d"] != nil {
		t.Errorf("key = %v, want the public half alone", set.Keys[0])
	}
}
