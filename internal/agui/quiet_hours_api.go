package agui

import (
	"context"
	"net/http"

	"github.com/chetto1983/aura/internal/cron"
)

// quiet_hours_api.go serves the person's "Non disturbare" to the cockpit (operator, 2026-12-18):
// GET reads it, PUT sets it, and {} turns it off. The window is the authenticated principal's own,
// so the routes take no identity.

// quietHoursBodyMaxBytes bounds a body that is two short times.
const quietHoursBodyMaxBytes = 1 << 10

// QuietHoursWindow is the window as the cockpit shows it: two "HH:MM" times, both empty when off.
type QuietHoursWindow struct {
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
}

// quietHoursService is the seam over the person's row (cron.Store).
type quietHoursService interface {
	QuietWindow(ctx context.Context, identityID string) (cron.QuietWindow, bool, error)
	SetQuietWindow(ctx context.Context, identityID string, window *cron.QuietWindow) error
}

// SetQuietHours wires the window. Until set, as without a database, the routes answer 503.
func (s *Server) SetQuietHours(service quietHoursService) { s.quietHours = service }

func (s *Server) registerQuietHoursRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/quiet-hours", s.handleGetQuietHours)
	mux.HandleFunc("PUT /api/quiet-hours", s.handleSetQuietHours)
}

func (s *Server) handleGetQuietHours(w http.ResponseWriter, r *http.Request) {
	answerService(w, "quiet_hours", s.quietHours, func(service quietHoursService) (QuietHoursWindow, error) {
		window, on, err := service.QuietWindow(r.Context(), scopedIdentityID(r.Context()))
		if err != nil || !on {
			return QuietHoursWindow{}, err
		}
		return QuietHoursWindow{Start: window.StartText(), End: window.EndText()}, nil
	})
}

// handleSetQuietHours keeps two different "HH:MM" times, or turns the window off on {}. Anything
// else, one time alone included, answers 400 "quiet_hours_invalid" before the store is asked.
func (s *Server) handleSetQuietHours(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Start *string `json:"start"`
		End   *string `json:"end"`
	}
	invalid := func() {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "quiet_hours_invalid"})
	}
	if err := strictDecodeJSON(w, r, &body, decodeOpts{maxBytes: quietHoursBodyMaxBytes}); err != nil || (body.Start == nil) != (body.End == nil) {
		invalid()
		return
	}
	var window *cron.QuietWindow
	answer := QuietHoursWindow{}
	if body.Start != nil {
		parsed, err := cron.ParseQuietWindow(*body.Start, *body.End)
		if err != nil {
			invalid()
			return
		}
		window, answer = &parsed, QuietHoursWindow{Start: parsed.StartText(), End: parsed.EndText()}
	}
	answerService(w, "quiet_hours", s.quietHours, func(service quietHoursService) (QuietHoursWindow, error) {
		return answer, service.SetQuietWindow(r.Context(), scopedIdentityID(r.Context()), window)
	})
}
