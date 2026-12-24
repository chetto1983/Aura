package mcp

import (
	"os"
	"strings"
	"testing"
)

// The cockpit's area is called Strumenti: what Aura reads in a refusal is what the person finds
// there.
func TestToolTextsNameTheArea(t *testing.T) {
	for _, file := range []string{"refusal.go", "remote_env.go"} {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(source), "Strumenti → Connettori") {
			t.Errorf("%s does not name Strumenti → Connettori", file)
		}
		if strings.Contains(string(source), "Governance →") {
			t.Errorf("%s still names the area Governance", file)
		}
	}
}
