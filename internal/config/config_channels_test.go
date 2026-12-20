package config

import (
	"testing"

	"github.com/chetto1983/aura/internal/sidecarurl"
)

// TestPhase13ConfigDefaultsAndOverrides locks the Phase 13 channels/setup/
// multimodal knobs (split out of config_test.go on the 13-04 touch to keep that
// file under the 600-LOC cap). Defaults: AURA_SETUP_BIND on :9081 (a loopback
// port DISTINCT from the AG-UI :9080, the separate-port requirement /
// T-13-04-SetupExposure), the multimodal sidecar route (local GLM-OCR),
// AURA_SETUP_TOKEN empty (generated at boot, 13-07), and the sidecar URL/model
// knobs (upstream naming) with their documented fallbacks. Overrides honored.
func TestPhase13ConfigDefaultsAndOverrides(t *testing.T) {
	clearPostgresEnv(t)

	cfg := LoadDB()
	if cfg.SetupBind != "127.0.0.1:9081" {
		t.Errorf("SetupBind default = %q, want 127.0.0.1:9081", cfg.SetupBind)
	}
	// Separate-port requirement: the setup bind must NOT collide with AG-UI's :9080.
	if cfg.SetupBind == cfg.AGUIBind {
		t.Errorf("SetupBind (%q) must differ from AGUIBind (%q)", cfg.SetupBind, cfg.AGUIBind)
	}
	if cfg.SetupToken != "" {
		t.Errorf("SetupToken default = %q, want empty (generated at boot)", cfg.SetupToken)
	}
	if cfg.TTSVoice != "if_sara" {
		t.Errorf("TTSVoice default = %q, want if_sara", cfg.TTSVoice)
	}
	if cfg.TTSCloudVoice != "" {
		t.Errorf("TTSCloudVoice default = %q, want empty", cfg.TTSCloudVoice)
	}
	if cfg.TTSFormat != "opus" {
		t.Errorf("TTSFormat default = %q, want opus", cfg.TTSFormat)
	}
	// URL/model knobs with no default stay empty until the operator wires the sidecars.
	if cfg.MultimodalBaseURL != "" || cfg.STTBaseURL != "" || cfg.TTSBaseURL != "" {
		t.Errorf("sidecar base URLs should default empty, got mm=%q stt=%q tts=%q",
			cfg.MultimodalBaseURL, cfg.STTBaseURL, cfg.TTSBaseURL)
	}

	t.Setenv("AURA_SETUP_BIND", "0.0.0.0:9099")
	t.Setenv("AURA_SETUP_TOKEN", "tok-123")
	t.Setenv("MULTIMODAL_BASE_URL", "http://aura-ocr-vl:8082/v1")
	t.Setenv("MULTIMODAL_MODEL", "glm-ocr")
	t.Setenv("STT_BASE_URL", "http://aura-stt:9000/v1")
	t.Setenv("STT_MODEL", "large-v3-turbo")
	t.Setenv("TTS_BASE_URL", "http://aura-tts:8880/v1")
	t.Setenv("TTS_VOICE", "if_other")
	t.Setenv("AURA_TTS_CLOUD_VOICE", "cloud_voice")
	t.Setenv("TTS_FORMAT", "mp3")

	cfg = LoadDB()
	if cfg.SetupBind != "0.0.0.0:9099" {
		t.Errorf("SetupBind override = %q", cfg.SetupBind)
	}
	if cfg.SetupToken != "tok-123" {
		t.Errorf("SetupToken override = %q", cfg.SetupToken)
	}
	if cfg.MultimodalBaseURL != "http://aura-ocr-vl:8082/v1" {
		t.Errorf("MultimodalBaseURL override = %q", cfg.MultimodalBaseURL)
	}
	if cfg.MultimodalModel != "glm-ocr" {
		t.Errorf("MultimodalModel override = %q", cfg.MultimodalModel)
	}
	if cfg.STTBaseURL != "http://aura-stt:9000/v1" || cfg.STTModel != "large-v3-turbo" {
		t.Errorf("STT override = %q / %q", cfg.STTBaseURL, cfg.STTModel)
	}
	if cfg.TTSBaseURL != "http://aura-tts:8880/v1" || cfg.TTSVoice != "if_other" ||
		cfg.TTSCloudVoice != "cloud_voice" || cfg.TTSFormat != "mp3" {
		t.Errorf("TTS override = %q / %q / %q / %q", cfg.TTSBaseURL, cfg.TTSVoice, cfg.TTSCloudVoice, cfg.TTSFormat)
	}
}

// TestWhatsAppBridgeConfigDefaultAndOverride locks the private bridge management
// endpoint and credential independently from the MCP OAuth transport.
func TestWhatsAppBridgeConfigDefaultAndOverride(t *testing.T) {
	clearPostgresEnv(t)
	t.Setenv("AURA_IN_CONTAINER", "1")
	t.Setenv("AURA_WHATSAPP_BRIDGE_TOKEN", "")

	if cfg := LoadDB(); cfg.WhatsAppBridgeURL != "http://whatsapp:8081" || cfg.WhatsAppBridgeToken != "" {
		t.Errorf("WhatsApp bridge defaults = %q / %q", cfg.WhatsAppBridgeURL, cfg.WhatsAppBridgeToken)
	}

	t.Setenv("AURA_WHATSAPP_BRIDGE_URL", "http://127.0.0.1:8094")
	t.Setenv("AURA_WHATSAPP_BRIDGE_TOKEN", "deployment-secret")
	if cfg := LoadDB(); cfg.WhatsAppBridgeURL != "http://127.0.0.1:8094" || cfg.WhatsAppBridgeToken != "deployment-secret" {
		t.Errorf("WhatsApp bridge overrides = %q / %q", cfg.WhatsAppBridgeURL, cfg.WhatsAppBridgeToken)
	}
}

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
