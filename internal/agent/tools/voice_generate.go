package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	pathpkg "path"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/chetto1983/aura/internal/multimodal"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

const (
	maxVoiceLines     = 40
	maxVoiceLineRunes = 1000
	// A cloud voice answers a call in seconds and the local one shares its cores between the calls.
	voiceConcurrency = 3
)

// VoiceSynthesizer speaks a text as MP3 with the voice Aura itself speaks with: the local sidecar,
// or the cloud model the cockpit routes speech to.
type VoiceSynthesizer interface {
	Synthesize(ctx context.Context, text string) ([]byte, error)
}

// VoiceGenerate writes spoken lines into the box, for a video or an audio the agent is making. The
// box cannot reach the speech service, which is on Aura's own network.
type VoiceGenerate struct {
	Voice  VoiceSynthesizer
	Router *usersandbox.SandboxRouter
}

type voiceGenerateArgs struct {
	Lines  []string `json:"lines"`
	Folder string   `json:"folder"`
}

type spokenLine struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

func (t *VoiceGenerate) Spec() Spec {
	return Spec{
		Name:    "voice_generate",
		Summary: "Speak lines of text with Aura's voice into MP3 files in /workspace, for a video or an audio.",
		Description: "Speak lines of text with Aura's own voice and write each one as an MP3 in /workspace: " +
			"voice-1.mp3 for the first line, voice-2.mp3 for the second. Use it for the voice-over of a video, or for an audio " +
			"the operator asked for (then send_file it). Not to answer aloud: the operator has a button for that. " +
			"The language is the text's own. Write numbers, hours and abbreviations as they are said: " +
			"\"ore otto\", \"due milioni\". Files of the same name are replaced. " +
			"Example: {\"lines\":[\"Lunedì, ore otto.\",\"Ci pensa Aura.\"],\"folder\":\"/workspace/reels/lancio\"}.",
		Parameters: json.RawMessage(`{
  "type": "object",
  "properties": {
    "lines": {"type": "array", "minItems": 1, "maxItems": 40, "items": {"type": "string", "minLength": 1, "maxLength": 1000}, "description": "What to say, one file for each line, in order."},
    "folder": {"type": "string", "description": "The folder under /workspace the files go in."}
  },
  "required": ["lines", "folder"]
}`),
		Deferred: true,
		Mutating: true, OperationScope: OperationScopeAgent, OperationNormalizer: OperationNormalizerCanonical,
		ReplayPolicy: ReplayToolResult,
	}
}

func (t *VoiceGenerate) Execute(ctx context.Context, raw json.RawMessage) (ToolResult, error) {
	var args voiceGenerateArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return ToolResult{}, fmt.Errorf("voice_generate args: %w", err)
	}
	if t.Voice == nil {
		return errorResult("voice_unavailable", "Aura has no voice configured. Tell the operator; do not try again."), nil
	}
	lines, err := speakableLines(args.Lines)
	if err != nil {
		return ToolResult{}, err
	}
	folder, err := voiceFolder(args.Folder)
	if err != nil {
		return ToolResult{}, err
	}
	// Before the lines are spoken: a cloud voice is paid.
	handle, routeErr := t.Router.Route(ctx)
	if routeErr != nil {
		return sandboxUnavailableResult("voice_generate", routeErr), nil
	}

	files := make([]spokenLine, len(lines))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(voiceConcurrency)
	for i, line := range lines {
		group.Go(func() error {
			audio, err := t.Voice.Synthesize(groupCtx, line)
			if err != nil {
				return fmt.Errorf("voice_generate: line %d: %w", i+1, err)
			}
			files[i] = spokenLine{Path: pathpkg.Join(folder, fmt.Sprintf("voice-%d.mp3", i+1)), Text: line}
			if err := writeBoxFile(groupCtx, t.Router, handle, files[i].Path, int64(len(audio)), bytes.NewReader(audio)); err != nil {
				return fmt.Errorf("voice_generate: %w", err)
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return ToolResult{}, err
	}
	out, err := json.Marshal(map[string]any{"files": files})
	if err != nil {
		return ToolResult{}, fmt.Errorf("voice_generate: marshal result: %w", err)
	}
	return NewResult(ctx, string(out))
}

func speakableLines(lines []string) ([]string, error) {
	if len(lines) == 0 || len(lines) > maxVoiceLines {
		return nil, fmt.Errorf("voice_generate: lines must be 1 to %d", maxVoiceLines)
	}
	spoken := make([]string, len(lines))
	for i, line := range lines {
		text, truncated := multimodal.PrepareSpeech(line, maxVoiceLineRunes)
		if truncated {
			return nil, fmt.Errorf("voice_generate: line %d is over %d characters; split it", i+1, maxVoiceLineRunes)
		}
		if text == "" {
			return nil, fmt.Errorf("voice_generate: line %d has nothing to say", i+1)
		}
		spoken[i] = text
	}
	return spoken, nil
}

func voiceFolder(folder string) (string, error) {
	if strings.TrimSpace(folder) == "" {
		return "", errors.New("voice_generate: folder is required")
	}
	path, err := boxPathArg("voice_generate", folder)
	if err != nil {
		return "", err
	}
	if path != boxWorkspaceRoot && !strings.HasPrefix(path, boxWorkspaceRoot+"/") {
		return "", fmt.Errorf("voice_generate: folder must be under %s", boxWorkspaceRoot)
	}
	return path, boxWriteRefusal("voice_generate", path)
}
