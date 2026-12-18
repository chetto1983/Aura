package agui

import (
	"net/http"
)

// mail_alert_api.go serves the important-mail alerts' switch to the cockpit
// (docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md). The alerts are the
// authenticated principal's own, so the routes take no identity.

// MailAlertStatus is the switch and the person's settings as the cockpit shows them.
type MailAlertStatus struct {
	Enabled   bool   `json:"enabled"`
	Sentence  string `json:"sentence"`
	Memory    bool   `json:"memory"`
	Documents bool   `json:"documents"`
}

// mailAlertService is the seam over the identity's one mail_alert task and its settings.
type mailAlertService = switchService[MailAlertStatus]

// SetMailAlert wires the switch. Until set, as without a database, the routes answer 503.
func (s *Server) SetMailAlert(service mailAlertService) { s.mailAlert = service }

func (s *Server) registerMailAlertRoutes(mux *http.ServeMux) {
	registerSwitch(mux, "/api/mail-alert", "mail_alert", func() switchService[MailAlertStatus] { return s.mailAlert })
}
