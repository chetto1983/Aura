// Package localsidecars runs a local model sidecar only while the cockpit routes its backend to
// it: the container is stopped while the backend is in the cloud, and started again when it comes
// back (docs/superpowers/specs/2026-12-04-cloud-sidecars-off-design.md). A module's containers
// follow its switch the same way (specs/2026-12-27-module-switch-design.md). Aura only starts and
// stops containers Compose created; it never creates or removes one.
package localsidecars

import "github.com/chetto1983/aura/internal/config"

// Backend is what a container serves: a model backend the cockpit routes either locally or to the
// cloud, or a module, by its name.
type Backend string

// The backends the cockpit routes: speech-to-text (aura-stt) and text-to-speech (aura-tts).
const (
	STT Backend = "stt"
	TTS Backend = "tts"
)

// Sidecar is a local container and the backend it serves.
type Sidecar struct {
	Name    string
	Backend Backend
	// After names the sidecar, listed before this one, that must be healthy first: Docker starts a
	// container without Compose's depends_on.
	After string
}

// DefaultSidecars is every model sidecar Aura may start or stop. The names are fixed here, and a
// module's in internal/modules: none comes from a request, a setting or the model.
func DefaultSidecars() []Sidecar {
	return []Sidecar{{Name: "aura-stt", Backend: STT}, {Name: "aura-tts", Backend: TTS}}
}

// Wanted says which backends route to their local sidecar under cfg. The rule is the speech
// clients' own (multimodal.STTConfigFrom, TTSConfigFrom): a cloud model wins over the local URL.
func Wanted(cfg *config.Config) map[Backend]bool {
	return map[Backend]bool{
		STT: cfg.STTCloudModel == "" && cfg.STTBaseURL != "",
		TTS: cfg.TTSModel == "" && cfg.TTSBaseURL != "",
	}
}
