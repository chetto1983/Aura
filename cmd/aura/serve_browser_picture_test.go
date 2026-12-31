package main

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// pictureBox is a backend with one running browser box that answers a relay's one frame.
type pictureBox struct {
	usersandbox.Backend
	res      usersandbox.ExecResult
	hang     bool
	commands []string
}

func (*pictureBox) RunningBrowserBoxes(context.Context) ([]usersandbox.BoxHandle, error) {
	return []usersandbox.BoxHandle{{ContainerID: "c-alice", IdentityID: "alice", Kind: usersandbox.Browser}}, nil
}

func (b *pictureBox) Exec(ctx context.Context, h usersandbox.BoxHandle, req usersandbox.ExecRequest) (usersandbox.ExecResult, error) {
	b.commands = append(b.commands, h.ContainerID+": "+req.Command)
	if b.hang {
		<-ctx.Done()
		return usersandbox.ExecResult{}, ctx.Err()
	}
	return b.res, nil
}

func takePicture(ctx context.Context, box *pictureBox, identity string) ([]byte, error) {
	router := usersandbox.NewSandboxRouter(box, config.SandboxConfig{})
	return sandboxBrowserRelay{router: router}.Picture(identityctx.WithIdentityID(ctx, identity), "portal")
}

func frameLine(picture []byte) []byte {
	return []byte(`{"type":"frame","data":"` + base64.StdEncoding.EncodeToString(picture) + `","metadata":{"deviceWidth":1280}}` + "\n")
}

func TestBrowserPictureReadsOneFrameOfTheCallersBox(t *testing.T) {
	want := []byte{0xff, 0xd8, 'p', 0xff, 0xd9}
	box := &pictureBox{res: usersandbox.ExecResult{Stdout: frameLine(want)}}
	got, err := takePicture(t.Context(), box, "alice")
	if err != nil || string(got) != string(want) {
		t.Fatalf("Picture = %q, %v", got, err)
	}
	if len(box.commands) != 1 || box.commands[0] != "c-alice: node /usr/local/lib/aura/browser-relay.mjs portal --once" {
		t.Fatalf("commands = %q", box.commands)
	}
}

// Another identity has no box here: nothing is run, and none is resolved (the backend's Resolve
// is the nil interface's, which would panic).
func TestBrowserPictureWithNoBoxRunsNothing(t *testing.T) {
	box := &pictureBox{}
	if _, err := takePicture(t.Context(), box, "bob"); !errors.Is(err, agui.ErrNoBrowser) {
		t.Fatalf("Picture = %v, want ErrNoBrowser", err)
	}
	if len(box.commands) != 0 {
		t.Fatalf("commands = %q, want none", box.commands)
	}
}

func TestBrowserPictureRefusesWhatIsNoFrame(t *testing.T) {
	whole := []byte{0xff, 0xd8, 'p', 0xff, 0xd9}
	for name, tc := range map[string]struct {
		res  usersandbox.ExecResult
		gone bool
	}{
		"no such session": {usersandbox.ExecResult{ExitCode: 2, Stdout: []byte(`{"type":"relay_error","reason":"no_such_session"}`)}, true},
		"garbage":         {usersandbox.ExecResult{Stdout: []byte("node: not found\n")}, false},
		"nothing":         {usersandbox.ExecResult{}, false},
		"half a line":     {usersandbox.ExecResult{Stdout: frameLine(whole)[:30]}, false},
		"half a picture":  {usersandbox.ExecResult{Stdout: frameLine(whole[:3])}, false},
		"not a picture":   {usersandbox.ExecResult{Stdout: frameLine([]byte("<html></html>"))}, false},
		"another message": {usersandbox.ExecResult{Stdout: []byte(`{"type":"status","connected":true}`)}, false},
	} {
		got, err := takePicture(t.Context(), &pictureBox{res: tc.res}, "alice")
		if err == nil || got != nil || errors.Is(err, agui.ErrNoBrowser) != tc.gone {
			t.Fatalf("%s: Picture = %q, %v", name, got, err)
		}
	}
}

// The box's exec sees the caller's deadline: DockerBackend.Exec kills its process group on it.
func TestBrowserPictureOfAHungRelayEndsWithTheDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := takePicture(ctx, &pictureBox{hang: true}, "alice"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Picture = %v, want the deadline", err)
	}
}
