package agui

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// browser_picture.go serves the chat card's picture of the page the browser is on (prd.md §12).
// One frame, read by a second client of the stream: it takes no viewer's place, starts no box and
// is kept nowhere.

// ErrNoBrowser is a picture asked of a browser that is not there: no box, or no such session.
var ErrNoBrowser = errors.New("no browser")

// BrowserPicture reads one JPEG of session's page in the box of the identity ctx carries.
type BrowserPicture interface {
	Picture(ctx context.Context, session string) ([]byte, error)
}

const browserPictureTimeout = 3 * time.Second

// SetBrowserPicture wires the card's picture. Without one the card has none.
func (s *Server) SetBrowserPicture(p BrowserPicture) { s.browserPicture = p }

func (s *Server) handleBrowserPicture(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	session := r.PathValue("session")
	// The private sign-in's page is shown only to the person signing in, in its view.
	if strings.HasPrefix(session, "chatgpt-") {
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "no_browser"})
		return
	}
	if !s.browserSessionAllowed(r.Context(), session) {
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "invalid_session"})
		return
	}
	// A page in a person's hands may show what they are typing.
	held := func() bool {
		return s.browserControl != nil && s.browserControl.Held(scopedIdentityID(r.Context()), session)
	}
	inControl := map[string]string{"error": "in_control"}
	if held() {
		writeJSONStatus(w, http.StatusConflict, inControl)
		return
	}
	if s.browserPicture == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), browserPictureTimeout)
	defer cancel()
	picture, err := s.browserPicture.Picture(ctx, session)
	switch {
	case r.Context().Err() != nil:
		// The card asked again, or the page was left: nobody reads this.
	case held():
		writeJSONStatus(w, http.StatusConflict, inControl)
	case errors.Is(err, ErrNoBrowser) || errors.Is(err, context.DeadlineExceeded):
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "no_browser"})
	case err != nil:
		slog.Warn("browser picture failed", "session", session, "err", err)
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "picture_failed"})
	default:
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", strconv.Itoa(len(picture)))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(picture)
	}
}
