package agui

import (
	"fmt"
	"log/slog"
	"net/http"
)

// browser_view.go sets the size of the page a viewer looks at (prd.md §12). A phone's view asks
// for the phone's size, so the page reflows instead of being drawn four times smaller; it takes no
// control. The page goes back to its own size when the viewer says so or its stream ends, and
// never stays at a phone's with nobody watching.

const (
	browserViewMinWidth  = 320
	browserViewMinHeight = 240
	browserViewMax       = 1280
	// A finger's screen is on a mobile network more often than not: at 15 frames per second a
	// page full of pictures being scrolled measured 14 Mbit/s, with no cap 73 (2026-12-31).
	browserTouchFPS = 15
	browserMouseFPS = 30
	// browserViewReset is the size the page has outside a view; the relay knows it.
	browserViewReset = "{\"type\":\"view_reset\"}\n"
)

func (s *Server) registerBrowserViewRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/browser/sessions/{session}/view", s.handleBrowserView)
	mux.HandleFunc("GET /api/browser/sessions/{session}/picture", s.handleBrowserPicture)
}

func (s *Server) handleBrowserView(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Width  int  `json:"width"`
		Height int  `json:"height"`
		Touch  bool `json:"touch"`
		Reset  bool `json:"reset"`
	}
	session, ok := s.browserPost(w, r, &body, "invalid_size")
	if !ok {
		return
	}
	if !body.Reset && (body.Width < browserViewMinWidth || body.Width > browserViewMax ||
		body.Height < browserViewMinHeight || body.Height > browserViewMax) {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_size"})
		return
	}
	viewer := s.browserViewers.get(browserViewerKey(r.Context(), session))
	if viewer == nil || viewer.resize(body.Width, body.Height, body.Touch, body.Reset) != nil {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "no_live_view"})
		return
	}
	// A view that opens already in control says only now that a finger is on it.
	if !body.Reset && viewer.touch.Swap(body.Touch) != body.Touch && s.hasBrowserControl(r.Context(), session, viewer) &&
		s.tellBrowserHold(r.Context(), session, viewer) != nil {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "no_live_view"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// resize tells the relay the page's size and the viewer's frame rate, or with reset gives the
// page its own size back.
func (b *browserViewer) resize(width, height int, touch, reset bool) error {
	if reset {
		b.sized.Store(false)
		return b.send([]byte(browserViewReset))
	}
	fps := browserMouseFPS
	if touch {
		fps = browserTouchFPS
	}
	// Before the relay hears of it: a viewer replacing this one meanwhile must know.
	b.sized.Store(true)
	return b.send(fmt.Appendf(nil, "{\"type\":\"config\",\"maxFps\":%d}\n{\"type\":\"view\",\"width\":%d,\"height\":%d}\n", fps, width, height))
}

// leave ends the viewer's input. The session's last viewer first gives the page its own size
// back: a newer one that took the session over sizes it, or gives it back, itself.
func (b *browserViewer) leave(last bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if last && b.sized.Load() {
		if _, err := b.in.Write([]byte(browserViewReset)); err != nil {
			slog.Debug("the browser closed before its page got its size back")
		}
	}
	_ = b.in.Close()
}
