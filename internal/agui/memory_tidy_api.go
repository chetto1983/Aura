package agui

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// memory_tidy_api.go serves the weekly memory tidy's switch to the cockpit
// (docs/superpowers/specs/2026-12-12-memory-tidy-system-job-design.md). The tidy is the
// authenticated principal's own, so the routes take no identity.

// memoryTidyBodyMaxBytes bounds a body that is one boolean.
const memoryTidyBodyMaxBytes = 1 << 10

// MemoryTidyStatus is the switch as the cockpit shows it.
type MemoryTidyStatus struct {
	Enabled       bool       `json:"enabled"`
	NextRunAt     *time.Time `json:"next_run_at"` // null when off
	TZ            string     `json:"tz,omitempty"`
	LastRunFailed bool       `json:"last_run_failed"`
}

// memoryTidyService is the seam over the scheduler's one tidy task of an identity.
type memoryTidyService interface {
	Status(ctx context.Context, identityID string) (MemoryTidyStatus, error)
	SetEnabled(ctx context.Context, identityID string, on bool) (MemoryTidyStatus, error)
}

// SetMemoryTidy wires the switch. Until set, as without a memory server, the routes answer 503.
func (s *Server) SetMemoryTidy(service memoryTidyService) { s.memoryTidy = service }

func (s *Server) registerMemoryTidyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/memory-tidy", s.handleMemoryTidyStatus)
	mux.HandleFunc("PUT /api/memory-tidy", s.handleMemoryTidySwitch)
}

func (s *Server) handleMemoryTidyStatus(w http.ResponseWriter, r *http.Request) {
	s.answerMemoryTidy(w, func(service memoryTidyService) (MemoryTidyStatus, error) {
		return service.Status(r.Context(), scopedIdentityID(r.Context()))
	})
}

func (s *Server) handleMemoryTidySwitch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := strictDecodeJSON(w, r, &body, decodeOpts{maxBytes: memoryTidyBodyMaxBytes}); err != nil || body.Enabled == nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	s.answerMemoryTidy(w, func(service memoryTidyService) (MemoryTidyStatus, error) {
		return service.SetEnabled(r.Context(), scopedIdentityID(r.Context()), *body.Enabled)
	})
}

// answerMemoryTidy keeps the wire to fixed words: a cause can name the database, so it stays in the
// log.
func (s *Server) answerMemoryTidy(w http.ResponseWriter, ask func(memoryTidyService) (MemoryTidyStatus, error)) {
	if s.memoryTidy == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "memory_tidy_unavailable"})
		return
	}
	status, err := ask(s.memoryTidy)
	if err != nil {
		slog.Warn("agui: memory tidy", "err", sanitizeErr(err))
		writeJSONStatus(w, http.StatusInternalServerError, map[string]string{"error": "memory_tidy_failed"})
		return
	}
	writeJSON(w, status)
}
