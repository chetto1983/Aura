package webauth

import (
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/mcp"
)

// The mail recipe dials sidecarurl.Gofer()+"/mcp": the Compose name inside the appliance, the
// loopback publish outside it. Aura must mint for either spelling, with or without the slash;
// Gofer's root is not its MCP endpoint, and no other port or host borrows the allowance, the
// retired PIM's included.
func TestAllowedMCPResourceAcceptsGofer(t *testing.T) {
	for resource, want := range map[string]bool{
		"http://aura-gofer:8090/mcp":   true,
		"http://aura-gofer:8090/mcp/":  true,
		"http://127.0.0.1:8097/mcp":    true,
		"http://127.0.0.1:8097/mcp/":   true,
		"http://aura-gofer:8090/":      false,
		"http://aura-gofer:8090":       false,
		"http://127.0.0.1:8097/":       false,
		"http://aura-gofer:8097/mcp":   false,
		"http://127.0.0.1:8090/mcp":    false,
		"https://aura-gofer:8090/mcp":  false,
		"http://evil.example:8090/mcp": false,
		"http://aura-gofer:8090/mcp?x": false,
		"http://aura-pim-mcp:8080/":    false,
		"http://127.0.0.1:8093/":       false,
	} {
		if got := allowedMCPResource(resource); got != want {
			t.Errorf("allowedMCPResource(%q) = %v, want %v", resource, got, want)
		}
	}
}

// The edge mints Gofer's web client an identity assertion for its own audience; Gofer's /mcp
// stays allowed beside it, and no neighbouring path borrows the allowance.
func TestAllowedMCPResourceMailEdge(t *testing.T) {
	for resource, want := range map[string]bool{
		mcp.MailEdgeAudience:                       true,
		mcp.MailEdgeAudience + "/":                 true,
		"http://aura-gofer:8090/mcp":               true,
		"http://aura-gofer:8090/MailClient":        false,
		"http://aura-gofer:8090/MailClient/":       false,
		"http://aura-gofer:8090/MailClient/edge/x": false,
		"http://127.0.0.1:8097/MailClient/edge":    false,
		"https://aura-gofer:8090/MailClient/edge":  false,
	} {
		if got := allowedMCPResource(resource); got != want {
			t.Errorf("allowedMCPResource(%q) = %v, want %v", resource, got, want)
		}
	}
}

// The edge assertion is the same first-party token, bound to the edge audience: its aud is
// what Gofer compares, and its subject the identity.
func TestIssueFirstPartyTokenForTheMailEdge(t *testing.T) {
	server, jwtStub, _ := firstPartyTestServer(t, time.Unix(1_788_303_600, 0).UTC())
	const identity = "b130c94d-a213-463a-a797-ec124104363a"
	if _, err := server.IssueFirstPartyToken(t.Context(), mcp.MailEdgeAudience, identity); err != nil {
		t.Fatal(err)
	}
	if jwtStub.claims[mcpResourceClaim] != mcp.MailEdgeAudience || jwtStub.claims[mcpSubjectClaim] != identity {
		t.Fatalf("claims = %#v", jwtStub.claims)
	}
}

// The crm recipe dials sidecarurl.CRM()+"/mcp", and Relaticle's guard accepts either spelling with or
// without the slash. Relaticle's root is its panel, never a token audience.
func TestAllowedMCPResourceAcceptsCRM(t *testing.T) {
	for resource, want := range map[string]bool{
		"http://aura-crm:8080/mcp":     true,
		"http://aura-crm:8080/mcp/":    true,
		"http://127.0.0.1:8098/mcp":    true,
		"http://127.0.0.1:8098/mcp/":   true,
		"http://aura-crm:8080/":        false,
		"http://aura-crm:8080":         false,
		"http://127.0.0.1:8098/":       false,
		"http://aura-crm:8098/mcp":     false,
		"http://127.0.0.1:8080/mcp":    false,
		"https://aura-crm:8080/mcp":    false,
		"http://aura-crm:8080/mcp?x":   false,
		"http://aura-crm:8080/oauth/x": false,
	} {
		if got := allowedMCPResource(resource); got != want {
			t.Errorf("allowedMCPResource(%q) = %v, want %v", resource, got, want)
		}
	}
}

func TestNewOAuthServerNeedsItsServicesAndAnAbsoluteAddress(t *testing.T) {
	_, service := flowServer(t)
	whole := &mcpTokenPlugin{jwt: service, refresh: acceptingRefreshStore{}, keys: service.jwks}
	for name, tokens := range map[string]*mcpTokenPlugin{
		"no plugin":    nil,
		"no signer":    {refresh: whole.refresh, keys: whole.keys},
		"no refresher": {jwt: whole.jwt, keys: whole.keys},
		"no keys":      {jwt: whole.jwt, refresh: whole.refresh},
	} {
		if _, err := newOAuthServer("", tokens, nil, nil); err == nil {
			t.Errorf("%s: a server was built", name)
		}
	}
	for _, address := range []string{"aura.example.test", "/cockpit", "https://", "http://[::1"} {
		if _, err := newOAuthServer(address, whole, nil, nil); err == nil {
			t.Errorf("address %q accepted", address)
		}
	}
	if server, err := newOAuthServer("", whole, nil, nil); err != nil || server.publicURL != "" {
		t.Errorf("without a public address: %v", err)
	}
}

func TestTheCockpitCallbackIsAcceptedOnlyOnAurasOwnAddress(t *testing.T) {
	const callback = "/api/governance/mcp/authorization/callback"
	public := &OAuthServer{publicURL: "https://aura.example.test"}
	for raw, want := range map[string]bool{
		"https://aura.example.test" + callback:       true,
		"https://AURA.example.test" + callback:       true,
		"http://aura.example.test" + callback:        false,
		"https://aura.example.test:8443" + callback:  false,
		"https://aura.example.test.evil" + callback:  false,
		"https://aura.example.test/another/callback": false,
	} {
		if got := public.redirectAllowed(raw); got != want {
			t.Errorf("redirectAllowed(%q) = %v, want %v", raw, got, want)
		}
	}
	if (&OAuthServer{}).redirectAllowed("https://aura.example.test" + callback) {
		t.Error("without a public address a remote callback was accepted")
	}
}

func TestSelectScopes(t *testing.T) {
	const tools, manage = mcp.AuraOAuthToolsScope, mcp.AuraOAuthManageScope
	for raw, want := range map[string]string{
		"":                                       tools,
		"offline_access " + tools:                tools + " offline_access",
		manage + " " + tools + " " + manage:      tools + " " + manage,
		"offline_access " + manage + " " + tools: tools + " " + manage + " offline_access",
	} {
		if got, ok := selectScopes(raw); !ok || got != want {
			t.Errorf("selectScopes(%q) = %q %v, want %q", raw, got, ok, want)
		}
	}
	if got, ok := selectScopes(tools + " admin"); ok || got != "" {
		t.Errorf("an unknown scope gave %q %v", got, ok)
	}
}
