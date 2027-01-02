package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

type fakeVoice struct {
	mu     sync.Mutex
	spoken []string
	err    error
}

func (v *fakeVoice) Synthesize(_ context.Context, text string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.spoken = append(v.spoken, text)
	if v.err != nil {
		return nil, v.err
	}
	return []byte("mp3:" + text), nil
}

func TestVoiceGenerateWritesEachLineInOrder(t *testing.T) {
	box := &fakeBox{}
	tool := &VoiceGenerate{Voice: &fakeVoice{}, Router: routerWith(box)}
	result, err := tool.Execute(toolTestContext(t), json.RawMessage(`{"lines":["Lunedì, **ore otto**.","Ci pensa Aura.","Fine."],"folder":"reels/lancio"}`))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct{ Files []spokenLine }
	if err := json.Unmarshal([]byte(result.Preview), &payload); err != nil {
		t.Fatalf("result %q: %v", result.Preview, err)
	}
	want := []spokenLine{
		{"/workspace/reels/lancio/voice-1.mp3", "Lunedì, ore otto."},
		{"/workspace/reels/lancio/voice-2.mp3", "Ci pensa Aura."},
		{"/workspace/reels/lancio/voice-3.mp3", "Fine."},
	}
	if len(payload.Files) != len(want) {
		t.Fatalf("files = %+v", payload.Files)
	}
	for i, file := range want {
		if payload.Files[i] != file {
			t.Errorf("file %d = %+v, want %+v", i, payload.Files[i], file)
		}
		if got := box.written[file.Path]; got != "mp3:"+file.Text {
			t.Errorf("%s holds %q", file.Path, got)
		}
	}
}

// A cloud voice is paid, so a call that cannot end well says nothing.
func TestVoiceGenerateRefusesBeforeSpeaking(t *testing.T) {
	long := strings.Repeat("a", maxVoiceLineRunes+1)
	for name, args := range map[string]string{
		"no lines":             `{"lines":[],"folder":"reels"}`,
		"too many":             `{"lines":["a"` + strings.Repeat(`,"a"`, maxVoiceLines) + `],"folder":"reels"}`,
		"one too long":         `{"lines":["ciao","` + long + `"],"folder":"reels"}`,
		"one unspeakable":      `{"lines":["ciao","😊"],"folder":"reels"}`,
		"no folder":            `{"lines":["ciao"],"folder":" "}`,
		"out of the workspace": `{"lines":["ciao"],"folder":"/workspace/../etc"}`,
		"a look-alike":         `{"lines":["ciao"],"folder":"/workspaces"}`,
		"the scratch mount":    `{"lines":["ciao"],"folder":"/workspace/.scratch/x"}`,
		"a home":               `{"lines":["ciao"],"folder":"~/x"}`,
		"not JSON":             `{`,
	} {
		t.Run(name, func(t *testing.T) {
			voice, box := &fakeVoice{}, &fakeBox{}
			if _, err := (&VoiceGenerate{Voice: voice, Router: routerWith(box)}).Execute(toolTestContext(t), json.RawMessage(args)); err == nil {
				t.Error("accepted")
			}
			if len(voice.spoken) != 0 || len(box.written) != 0 {
				t.Errorf("spoke %q, wrote %v", voice.spoken, box.written)
			}
		})
	}
}

func TestVoiceGenerateWithoutABoxOrAVoice(t *testing.T) {
	args := json.RawMessage(`{"lines":["ciao"],"folder":"reels"}`)
	voice := &fakeVoice{}
	result, err := (&VoiceGenerate{Voice: voice, Router: routerWith(&fakeBox{resolveE: errors.New("down")})}).Execute(toolTestContext(t), args)
	if err != nil || !strings.Contains(result.Preview, "sandbox_unavailable") || len(voice.spoken) != 0 {
		t.Errorf("no box: %q, %v, spoke %q", result.Preview, err, voice.spoken)
	}
	result, err = (&VoiceGenerate{Router: routerWith(&fakeBox{})}).Execute(toolTestContext(t), args)
	if err != nil || !strings.Contains(result.Preview, "voice_unavailable") {
		t.Errorf("no voice: %q, %v", result.Preview, err)
	}
}

func TestVoiceGenerateSaysWhatFailed(t *testing.T) {
	args := json.RawMessage(`{"lines":["ciao"],"folder":"reels"}`)
	_, err := (&VoiceGenerate{Voice: &fakeVoice{err: errors.New("HTTP 502")}, Router: routerWith(&fakeBox{})}).Execute(toolTestContext(t), args)
	if err == nil || !strings.Contains(err.Error(), "line 1: HTTP 502") {
		t.Errorf("voice: %v", err)
	}
	_, err = (&VoiceGenerate{Voice: &fakeVoice{}, Router: routerWith(&fakeBox{writeE: errors.New("disk full")})}).Execute(toolTestContext(t), args)
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("write: %v", err)
	}
}
