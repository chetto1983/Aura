package agui

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/chetto1983/aura/internal/browsercontrol"
)

// browser_control.go records which viewer drives each box browser session (prd.md §12, "The
// operator takes the browser over", 2026-10-09). Control is a press: the control route takes it
// and gives it back, and input without it is refused, so a stray tap cannot stop Aura. The end of
// the viewer's stream releases it too. While a session is held the MCP bridge refuses the agent's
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

func (s *Server) releaseBrowserControl(ctx context.Context, session string, viewer *browserViewer) {
	if s.browserControl == nil {
		return
	}
	if s.browserControl.Release(scopedIdentityID(ctx), session, viewer) {
		slog.Info("browser session released to the agent", "session", session)
	}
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
	// never end.
	if !s.browserViewers.withCurrent(browserViewerKey(r.Context(), session), func(viewer *browserViewer) {
		if *body.Held {
			s.holdBrowserControl(r.Context(), session, viewer)
		} else {
			s.releaseBrowserControl(r.Context(), session, viewer)
		}
	}) {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "no_live_view"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
