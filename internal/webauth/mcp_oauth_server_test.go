package webauth

import "testing"

// The mail recipe dials sidecarurl.Gofer()+"/mcp": the Compose name inside the appliance, the
// loopback publish outside it. Aura must mint for either spelling, with or without the slash;
// Gofer's root is not its MCP endpoint, and no other port or host borrows the allowance.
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
	} {
		if got := allowedMCPResource(resource); got != want {
			t.Errorf("allowedMCPResource(%q) = %v, want %v", resource, got, want)
		}
	}
}
