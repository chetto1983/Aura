package config

import (
	"testing"

	"github.com/chetto1983/aura/internal/sidecarurl"
)

// The Settings relays reach the WhatsApp bridge where the MCP manager mounts it.
func TestSidecarURLsDefaultToWhereTheManagerMountsThem(t *testing.T) {
	clearPostgresEnv(t)
	t.Setenv("AURA_WHATSAPP_BRIDGE_URL", "")
	t.Setenv("AURA_WHATSAPP_BRIDGE_PORT", "9094")
	for _, tc := range []struct{ name, inContainer, bridge string }{
		{"container", "1", "http://whatsapp:8081"},
		{"native", "", "http://127.0.0.1:9094"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AURA_IN_CONTAINER", tc.inContainer)
			cfg := LoadDB()
			if cfg.WhatsAppBridgeURL != tc.bridge || cfg.WhatsAppBridgeURL != sidecarurl.WhatsAppBridge() {
				t.Errorf("WhatsAppBridgeURL = %q, want %q, where the manager mounts it (%q)",
					cfg.WhatsAppBridgeURL, tc.bridge, sidecarurl.WhatsAppBridge())
			}
		})
	}
}
