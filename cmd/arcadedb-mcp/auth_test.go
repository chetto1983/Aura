package main

import (
	"testing"

	"github.com/chetto1983/aura/internal/mcpresource"
)

// One server, two names. The canonical entry is what the protected-resource metadata
// advertises AND what MCP clients resolve as the server's address; the rest are only
// accepted, so the in-container agent's self-issued grant -- whose audience is pinned
// to its own dial URL -- keeps validating.
func TestSplitAudiencesKeepsCanonicalFirst(t *testing.T) {
	got := splitAudiences(" http://127.0.0.1:8096/mcp/ , http://aura-arcadedb-mcp:8096/mcp/ ")
	want := []string{"http://127.0.0.1:8096/mcp/", "http://aura-arcadedb-mcp:8096/mcp/"}
	if len(got) != len(want) {
		t.Fatalf("audiences = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("audiences[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestSplitAudiencesNeverReturnsEmpty(t *testing.T) {
	for _, raw := range []string{"", "   ", ",,", " , , "} {
		if got := splitAudiences(raw); len(got) == 0 {
			t.Fatalf("splitAudiences(%q) returned nothing; callers index [0]", raw)
		}
	}
}

func TestOAuthResourceConfigUsesGenericEnvironment(t *testing.T) {
	t.Setenv("MCP_OAUTH_ISSUER", "https://issuer.example/")
	t.Setenv("MCP_OAUTH_JWKS_URL", "https://issuer.example/keys")
	t.Setenv("MCP_OAUTH_RESOURCE", "https://memory.example/mcp/")
	t.Setenv("MCP_OAUTH_SCOPE", "memory:tools")

	got := oauthResourceConfigFromEnv()
	if got.Issuers[0].Name != "https://issuer.example" ||
		got.Issuers[0].JWKSURL != "https://issuer.example/keys" ||
		got.Resource != "https://memory.example/mcp/" || got.Scope != "memory:tools" {
		t.Fatalf("OAuth config = %#v", got)
	}
}

func TestTrustedIssuersAreReadFromTheEnvironment(t *testing.T) {
	t.Setenv("MCP_OAUTH_ISSUER", "https://home.example/")
	t.Setenv("MCP_OAUTH_JWKS_URL", "http://aura:9080/oauth/jwks")
	t.Setenv("MCP_OAUTH_TRUSTED_ISSUERS",
		" https://accounts.google.com=https://www.googleapis.com/oauth2/v3/certs , https://keycloak.example/realms/aura ,, ")

	got := oauthResourceConfigFromEnv()
	want := []mcpresource.Issuer{
		// The home issuer keeps the split-horizon JWKS it is configured with: the
		// issuer is the name a client can reach, the JWKS the name this container can.
		{Name: "https://home.example", JWKSURL: "http://aura:9080/oauth/jwks"},
		{Name: "https://accounts.google.com", JWKSURL: "https://www.googleapis.com/oauth2/v3/certs"},
		// No `=`, so the default path applies — the same rule the home issuer follows.
		{Name: "https://keycloak.example/realms/aura", JWKSURL: "https://keycloak.example/realms/aura/oauth/jwks"},
	}
	if len(got.Issuers) != len(want) {
		t.Fatalf("issuers = %#v, want %d entries", got.Issuers, len(want))
	}
	for i, issuer := range want {
		if got.Issuers[i] != issuer {
			t.Fatalf("issuer %d = %#v, want %#v", i, got.Issuers[i], issuer)
		}
	}
}
