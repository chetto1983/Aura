package tools

import (
	"os"
	"strings"
	"testing"
)

// The cockpit's area is called Strumenti: what Aura reads in a tool's text is what the person
// finds there.
func TestToolTextsNameTheArea(t *testing.T) {
	for file, page := range map[string]string{
		"mcp_server.go":        "Strumenti → Connettori",
		"mcp_server_add.go":    "Strumenti → Connettori",
		"mcp_server_remove.go": "Strumenti → Connettori",
		"pack_install.go":      "Strumenti → Pacchetti",
		"pack_review.go":       "Strumenti → Pacchetti",
	} {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(source), page) {
			t.Errorf("%s does not name %q", file, page)
		}
		if strings.Contains(string(source), "Governance →") {
			t.Errorf("%s still names the area Governance", file)
		}
	}
}
