package agui

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/chetto1983/aura/internal/browsercontrol"
)

// browser_control.go records which viewer drives each box browser session (prd.md §12, "The
// operator takes the browser over", 2026-10-09). Control is a press: the control route takes it
// and gives it back, and input without it is refused, so a stray tap cannot stop Aura. It belongs to
// the person and not to the stream: a newer viewer of theirs inherits it, and a stream that drops
// keeps it for browserStreamGrace. While a session is held the MCP bridge refuses the agent's
// writes on it, and after release the agent's first element action by reference waits for a fresh
// snapshot.

// SetBrowserControl wires the registry the MCP bridge reads. Without one nobody can take
// control, and the live view only shows the page.
func (s *Server) SetBrowserControl(r *browsercontrol.Registry) { s.browserControl = r }

func (s *Server) registerBrowserControlRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/browser/sessions/{session}/control", s.handleBrowserControl)
}

func (s *Server) hasBrowserControl(ctx context.Context, session string, viewer *browserViewer) bool {
	return s.browserControl != nil && s.browserControl.HeldBy(scopedIdentityID(ctx), session, viewer)
}

func (s *Server) holdBrowserControl(ctx context.Context, session string, viewer *browserViewer) {
	if !s.hasBrowserControl(ctx, session, viewer) {
		s.browserControl.Hold(scopedIdentityID(ctx), session, viewer)
		slog.Info("browser session taken over by the operator", "session", session)
	}
}

// claimBrowser makes pw the input of the session's viewer, which has the control the one before had.
func (s *Server) claimBrowser(ctx context.Context, session string, pw *io.PipeWriter) *browserViewer {
	return s.browserViewers.claim(browserViewerKey(ctx, session), pw, func(from, to *browserViewer) {
		if s.browserControl != nil {
			s.browserControl.Transfer(scopedIdentityID(ctx), session, from, to)
		}
	})
}

func (s *Server) releaseBrowserControl(ctx context.Context, session string, viewer *browserViewer) {
	if s.browserControl == nil {
		return
	}
	if s.browserControl.Release(scopedIdentityID(ctx), session, viewer) {
		slog.Info("browser session released to the agent", "session", session)
	}
}

// tellBrowserHold tells the viewer's relay whether a person holds the page, and with a finger or
// not: for a finger the relay reads where the page takes text. The registry is read under the lock
// that orders the relay's lines, so the last one says how things are.
func (s *Server) tellBrowserHold(ctx context.Context, session string, viewer *browserViewer) error {
	viewer.mu.Lock()
	defer viewer.mu.Unlock()
	_, err := fmt.Fprintf(viewer.in, "{\"type\":\"hold\",\"on\":%t,\"touch\":%t}\n",
		s.hasBrowserControl(ctx, session, viewer), viewer.touch.Load())
	return err
}

// handleBrowserControl takes or releases the caller's own viewer's hold: {"held": true} takes the
// page, {"held": false} hands it back to the agent.
func (s *Server) handleBrowserControl(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Held *bool `json:"held"`
	}
	session, ok := s.browserPost(w, r, &body, "held_required")
	if !ok {
		return
	}
	if body.Held == nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "held_required"})
		return
	}
	if s.browserControl == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_control_unavailable"})
		return
	}
	// Only while the viewer is the session's: a hold taken for one that has just left would
	// never end. The relay is told outside: it may be slow to listen, and every other viewer would
	// wait.
	var viewer *browserViewer
	over := false
	if !s.browserViewers.withPosting(r, session, func(current *browserViewer) {
		viewer = current
		if *body.Held {
			s.holdBrowserControl(r.Context(), session, viewer)
		} else {
			s.releaseBrowserControl(r.Context(), session, viewer)
			// Its stream had dropped: the page was all it was kept for.
			if over = viewer.dropped.Load(); over {
				viewer.leaveNow()
			}
		}
	}) || !over && s.tellBrowserHold(r.Context(), session, viewer) != nil {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "no_live_view"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
