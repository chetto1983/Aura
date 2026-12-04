package localsidecars

import (
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/config"
)

func TestWantedTable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		backend Backend
		cfg     config.Config
		want    bool
	}{
		{"stt local URL, no cloud model", STT, config.Config{STTBaseURL: "http://aura-stt:9000/v1"}, true},
		{"stt cloud model set", STT, config.Config{STTBaseURL: "http://aura-stt:9000/v1", STTCloudModel: "openai/whisper-large-v3"}, false},
		{"stt neither set", STT, config.Config{}, false},
		{"tts local URL, no cloud model", TTS, config.Config{TTSBaseURL: "http://aura-tts:8880/v1"}, true},
		{"tts cloud model set", TTS, config.Config{TTSBaseURL: "http://aura-tts:8880/v1", TTSModel: "hexgrad/kokoro-82m"}, false},
		{"tts neither set", TTS, config.Config{}, false},
		{"tts follows its own switch, not stt's", TTS, config.Config{TTSBaseURL: "http://aura-tts:8880/v1", STTCloudModel: "openai/whisper-large-v3"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Wanted(&tc.cfg)[tc.backend]; got != tc.want {
				t.Fatalf("Wanted[%s] = %v, want %v", tc.backend, got, tc.want)
			}
		})
	}
}

func TestDefaultSidecars(t *testing.T) {
	want := []Sidecar{{Name: "aura-stt", Backend: STT}, {Name: "aura-tts", Backend: TTS}}
	if got := DefaultSidecars(); !reflect.DeepEqual(got, want) {
		t.Fatalf("DefaultSidecars = %v, want %v", got, want)
	}
}
