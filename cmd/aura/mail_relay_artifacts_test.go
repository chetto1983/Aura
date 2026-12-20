package main

import (
	"testing"

	"github.com/chetto1983/aura/internal/agui"
)

// Gofer builds Google's consent URL and exchanges the code with its own relay address, while the
// admin panel shows agui.ProviderAppsRelayRedirectURI as the URI to register. compose.yaml hands
// Gofer that same constant, so the address an operator registers is the one Google is sent.
func TestMailSidecarsAreToldTheGoogleRelay(t *testing.T) {
	compose := readProjectFile(t, repoRootForTest(t), "compose.yaml")
	want := "GOOGLE_OAUTH_RELAY_URL: " + agui.ProviderAppsRelayRedirectURI
	if !hasActiveEnvLine(composeServiceBlock(t, compose, "aura-gofer"), want) {
		t.Fatalf("aura-gofer is not told the Google relay the panel shows; want the line %q", want)
	}
}
