package tools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
)

// shelf is a library that holds one file, "sheet", for owner-1.
type shelf struct {
	body    io.Reader
	refuses bool // BringIntoThread: the file is of another conversation
	brought []string
}

func (s *shelf) OpenAgentFile(_ context.Context, identityID, assetID string) (io.ReadCloser, AgentFile, error) {
	if identityID != "owner-1" || assetID != "sheet" {
		return nil, AgentFile{}, errors.New("no rows in result set")
	}
	return io.NopCloser(s.body), AgentFile{FileName: "confronto.xlsx", MIMEType: "application/x-sheet"}, nil
}

func (s *shelf) BringIntoThread(_ context.Context, identityID, threadID, toolCallID, assetID string) error {
	if s.refuses {
		return errors.New("no rows in result set")
	}
	s.brought = append(s.brought, strings.Join([]string{identityID, threadID, toolCallID, assetID}, " "))
	return nil
}

// A worker's file is handed over by its id: the card names it as the library does, it is this call's,
// the channel can open its bytes, and nothing is stored again.
func TestSendFileDeliversAStoredFile(t *testing.T) {
	library, stored := &shelf{body: strings.NewReader("righe")}, &fakeDeliverer{}
	result, err := (&SendFile{Library: library, Assets: stored}).Execute(mediaCtx(t, t.TempDir()),
		json.RawMessage(`{"asset_id":" sheet ","path":"confronto.xlsx","caption":"I prezzi"}`))
	if err != nil || result.Meta == nil {
		t.Fatalf("result %+v, %v", result, err)
	}
	card := (*result.Meta)["artifact"].(map[string]any)
	path, _ := card["path"].(string)
	delete(card, "path")
	want := map[string]any{
		"filename": "confronto.xlsx", "caption": "I prezzi", "tool_call_id": "call-image", "size_bytes": int64(5),
		"asset_id": "sheet", "mime_type": "application/x-sheet",
	}
	if len(card) != len(want) {
		t.Errorf("card = %v, want %v", card, want)
	}
	for key, value := range want {
		if card[key] != value {
			t.Errorf("card %s = %v, want %v", key, card[key], value)
		}
	}
	if bytes, err := os.ReadFile(path); err != nil || string(bytes) != "righe" || filepath.Ext(path) != ".xlsx" {
		t.Errorf("the channel opens %q of %s, %v", bytes, path, err)
	}
	if len(library.brought) != 1 || library.brought[0] != "owner-1 thread call-image sheet" {
		t.Errorf("brought %v", library.brought)
	}
	if stored.calls != 0 {
		t.Errorf("stored again %d times", stored.calls)
	}
}

// Another person's file, one of another conversation, one that is gone and one there is no library for
// read the same, deliver nothing and leave nothing staged.
func TestSendFileRefusesAFileItCannotHandOver(t *testing.T) {
	const id = `{"asset_id":"sheet"}`
	previews := map[string]bool{}
	for name, c := range map[string]struct {
		library AgentFiles
		args    string
		as      string
	}{
		"gone":                       {&shelf{}, `{"asset_id":"other"}`, "owner-1"},
		"another person's":           {&shelf{body: strings.NewReader("x")}, id, "owner-2"},
		"of another conversation":    {&shelf{body: strings.NewReader("x"), refuses: true}, id, "owner-1"},
		"no identity":                {&shelf{body: strings.NewReader("x")}, id, ""},
		"no library":                 {nil, id, "owner-1"},
		"it breaks off while copied": {&shelf{body: io.MultiReader(strings.NewReader("x"), broken{})}, id, "owner-1"},
	} {
		runDir := t.TempDir()
		ctx := mediaCtx(t, runDir)
		if c.as != "owner-1" {
			ctx = WithToolCallContext(identityctx.WithIdentityID(context.Background(), c.as), "thread", "call", runDir, 8192)
		}
		result, err := (&SendFile{Library: c.library}).Execute(ctx, json.RawMessage(c.args))
		if err != nil || result.Meta != nil || !strings.Contains(result.Preview, "file_unreadable") {
			t.Errorf("%s = %+v, %v", name, result, err)
		}
		previews[result.Preview] = true
		if dirs := stagedMediaDirs(t, runDir); len(dirs) != 0 {
			t.Errorf("%s left %v staged", name, dirs)
		}
	}
	if len(previews) != 1 {
		t.Errorf("the refusals differ: %v", previews)
	}

	runDir := t.TempDir()
	library := &shelf{body: io.LimitReader(zeros{}, maxSendFileBytes+1)}
	result, err := (&SendFile{Library: library}).Execute(mediaCtx(t, runDir), json.RawMessage(id))
	if err != nil || result.Meta != nil || !strings.Contains(result.Preview, "file_too_large") || len(library.brought) != 0 || len(stagedMediaDirs(t, runDir)) != 0 {
		t.Errorf("a file over the limit = %+v, %v; brought %v", result, err, library.brought)
	}
}

type broken struct{}

func (broken) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { return len(p), nil }
