package agui

import (
	"net/http"
	"time"
)

// memory_tidy_api.go serves the weekly memory tidy's switch to the cockpit
// (docs/superpowers/specs/2026-12-12-memory-tidy-system-job-design.md). The tidy is the
// authenticated principal's own, so the routes take no identity.

// MemoryTidyStatus is the switch as the cockpit shows it.
type MemoryTidyStatus struct {
	Enabled       bool       `json:"enabled"`
	NextRunAt     *time.Time `json:"next_run_at"` // null when off
	TZ            string     `json:"tz,omitempty"`
	LastRunFailed bool       `json:"last_run_failed"`
}

// memoryTidyService is the seam over the scheduler's one tidy task of an identity.
type memoryTidyService = switchService[MemoryTidyStatus]

// SetMemoryTidy wires the switch. Until set, as without a memory server, the routes answer 503.
func (s *Server) SetMemoryTidy(service memoryTidyService) { s.memoryTidy = service }

func (s *Server) registerMemoryTidyRoutes(mux *http.ServeMux) {
	service := func() switchService[MemoryTidyStatus] { return s.memoryTidy }
	mux.HandleFunc("GET /api/memory-tidy", switchStatus("memory_tidy", service))
	mux.HandleFunc("PUT /api/memory-tidy", switchSet("memory_tidy", service))
}
