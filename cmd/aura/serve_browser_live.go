package main

// serve_browser_live.go wires the cockpit's live view of an agent-browser session (prd.md §12):
// the relay adapter over the sandbox router, and the parent-mux mounts. Ordinary browser
// sessions require agent.run. Reserved ChatGPT login sessions are additionally owner-checked
// by the AG-UI handler and need only the authenticated connection owner's session.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

const (
	browserStreamRoute  = "GET /api/browser/sessions/{session}/stream"
	browserViewRoute    = "POST /api/browser/sessions/{session}/view"
	browserInputRoute   = "POST /api/browser/sessions/{session}/input"
	browserControlRoute = "POST /api/browser/sessions/{session}/control"
	browserBackRoute    = "POST /api/browser/sessions/{session}/back"
	browserPictureRoute = "GET /api/browser/sessions/{session}/picture"
	// browserRelayScript is baked into docker/aura-sandbox (browser-relay.mjs).
	browserRelayScript = "/usr/local/lib/aura/browser-relay.mjs"
	// browserRelayNoStream is the relay's exit code for every relay_error it says.
	browserRelayNoStream = 2
)

func registerBrowserLiveRoutes(mux *http.ServeMux, aguiHandler http.Handler, auth agui.AuthDeps) {
	protected := agui.RequireCapability(aguiHandler, auth, agentRunCapability)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if chatGPTBrowserSessionPattern.MatchString(r.PathValue("session")) {
			aguiHandler.ServeHTTP(w, r)
			return
		}
		protected.ServeHTTP(w, r)
	})
	mux.Handle(browserStreamRoute, handler)
	mux.Handle(browserViewRoute, handler)
	mux.Handle(browserInputRoute, handler)
	mux.Handle(browserControlRoute, handler)
	mux.Handle(browserBackRoute, handler)
	mux.Handle(browserPictureRoute, handler)
}

// sandboxBrowserRelay opens the relay in the box of the identity ctx carries. The session name
// reaches the shell unquoted only because agui admits nothing but [A-Za-z0-9_-]{1,48}.
type sandboxBrowserRelay struct {
	router *usersandbox.SandboxRouter
}

func (r sandboxBrowserRelay) Open(ctx context.Context, session string, in io.ReadCloser, out io.Writer) (agui.BrowserRelayHandle, error) {
	h, err := r.router.RouteBrowser(ctx)
	if err != nil {
		return nil, err
	}
	handle, err := r.router.ExecStream(ctx, h, usersandbox.ExecRequest{
		Command: "node " + browserRelayScript + " " + session,
		Dir:     "/workspace",
	}, in, out)
	if err != nil {
		return nil, err
	}
	return handle, nil
}

// Picture reads one frame of session's page from the caller's running box. It starts none, and
// Exec ends the relay's process group when ctx ends.
func (r sandboxBrowserRelay) Picture(ctx context.Context, session string) ([]byte, error) {
	h, running, err := r.router.RunningBrowser(ctx)
	if err != nil {
		return nil, err
	}
	if !running {
		return nil, agui.ErrNoBrowser
	}
	res, err := r.router.Exec(ctx, h, usersandbox.ExecRequest{
		Command: "node " + browserRelayScript + " " + session + " --once",
		Dir:     "/workspace",
	})
	if err != nil {
		return nil, err
	}
	// The relay ends so when it has no stream to read: the session's browser is closed.
	if res.ExitCode == browserRelayNoStream {
		return nil, agui.ErrNoBrowser
	}
	return browserFrame(res.Stdout)
}

// browserFrame is the JPEG of the stream's frame line, only when it arrived whole.
func browserFrame(line []byte) ([]byte, error) {
	var frame struct {
		Type string `json:"type"`
		Data []byte `json:"data"`
	}
	if err := json.Unmarshal(line, &frame); err != nil {
		return nil, fmt.Errorf("browser picture: unreadable frame: %w", err)
	}
	if frame.Type != "frame" || !bytes.HasPrefix(frame.Data, []byte{0xff, 0xd8}) || !bytes.HasSuffix(frame.Data, []byte{0xff, 0xd9}) {
		return nil, fmt.Errorf("browser picture: no whole JPEG in a %q message of %d bytes", frame.Type, len(line))
	}
	return frame.Data, nil
}
