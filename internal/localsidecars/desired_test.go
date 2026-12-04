package localsidecars

import (
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/config"
)

func TestWantedTable(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  config.Config
		want bool
	}{
		{"local URL, no cloud model", config.Config{STTBaseURL: "http://aura-stt:9000/v1"}, true},
		{"cloud model set", config.Config{STTBaseURL: "http://aura-stt:9000/v1", STTCloudModel: "openai/whisper-large-v3"}, false},
		{"neither set", config.Config{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Wanted(&tc.cfg)[STT]; got != tc.want {
				t.Fatalf("Wanted[STT] = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDefaultSidecars(t *testing.T) {
	want := []Sidecar{{Name: "aura-stt", Backend: STT}}
	if got := DefaultSidecars(); !reflect.DeepEqual(got, want) {
		t.Fatalf("DefaultSidecars = %v, want %v", got, want)
	}
}
