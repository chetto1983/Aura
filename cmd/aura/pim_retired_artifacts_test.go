package main

import (
	"strings"
	"testing"
)

// The PIM left the stack on 2026-12-20: Gofer serves mail, calendar and contacts, and the updater
// removes the PIM's container and data volume from appliances (retire_pim). Nothing may start it
// again or hand it a setting, and no proxy route may lead to it.
func TestComposeHasNoPIM(t *testing.T) {
	root := repoRootForTest(t)
	compose := readProjectFile(t, root, "compose.yaml")
	for _, retired := range []string{"aura-pim-mcp", "aura-pim-data", "CALENDAR_MCP_", "AURA_PIM_"} {
		if strings.Contains(compose, retired) {
			t.Errorf("compose.yaml still names %q", retired)
		}
	}
	for _, rel := range []string{"caddy/Caddyfile", ".github/workflows/ci.yml", "scripts/mcp_live_integration.sh"} {
		if strings.Contains(readProjectFile(t, root, rel), "aura-pim-mcp") {
			t.Errorf("%s still names the retired PIM", rel)
		}
	}
}
