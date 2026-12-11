package main

import (
	"testing"

	"github.com/chetto1983/aura/internal/agui"
)

// The PIM sidecar and Gofer each build Google's consent URL and exchange the code with their own
// relay address, while the admin panel shows agui.PIMGoogleRelayRedirectURI as the URI to
// register. compose.yaml hands both that same constant, so the address an operator registers is
// the one Google is sent.
func TestMailSidecarsAreToldTheGoogleRelay(t *testing.T) {
	compose := readProjectFile(t, repoRootForTest(t), "compose.yaml")
	for service, variable := range map[string]string{
		"aura-pim-mcp": "CALENDAR_MCP_CalendarMcp__GoogleOAuthRelayUrl",
		"aura-gofer":   "GOOGLE_OAUTH_RELAY_URL",
	} {
		want := variable + ": " + agui.PIMGoogleRelayRedirectURI
		if !hasActiveEnvLine(composeServiceBlock(t, compose, service), want) {
			t.Fatalf("%s is not told the Google relay the panel shows; want the line %q", service, want)
		}
	}
}
