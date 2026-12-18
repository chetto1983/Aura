package agui

import (
	"context"
	"net/http"

	"github.com/chetto1983/aura/internal/mailalert"
)

// mail_alert_api.go serves the important-mail alerts' switch and the person's criterion to the
// cockpit (docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md). The alerts are the
// authenticated principal's own, so the routes take no identity.

// mailAlertBodyMaxBytes bounds a body with the switch and "Avvisami per…": 300 characters a JSON
// encoder wrote as surrogate-pair escapes take 3,600 bytes.
const mailAlertBodyMaxBytes = 8 << 10

// MailAlertStatus is the switch and the person's settings as the cockpit shows them.
type MailAlertStatus struct {
	Enabled   bool   `json:"enabled"`
	Sentence  string `json:"sentence"`
	Memory    bool   `json:"memory"`
	Documents bool   `json:"documents"`
}

// mailAlertService is the seam over the identity's one mail_alert task and its settings.
type mailAlertService interface {
	switchService[MailAlertStatus]
	SetSentence(ctx context.Context, identityID, sentence string) (MailAlertStatus, error)
}

// SetMailAlert wires the switch. Until set, as without a database, the routes answer 503.
func (s *Server) SetMailAlert(service mailAlertService) { s.mailAlert = service }

func (s *Server) registerMailAlertRoutes(mux *http.ServeMux) {
	service := func() switchService[MailAlertStatus] { return s.mailAlert }
	mux.HandleFunc("GET /api/mail-alert", switchStatus("mail_alert", service))
	mux.HandleFunc("PUT /api/mail-alert", s.handleSetMailAlert)
}

// handleSetMailAlert sets the sentence, the switch, or both, the sentence first. The sentence is
// kept as mailalert.CleanSentence leaves it, and one past 300 characters answers 400
// "sentence_too_long" before the service is asked.
func (s *Server) handleSetMailAlert(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled  *bool   `json:"enabled"`
		Sentence *string `json:"sentence"`
	}
	if err := strictDecodeJSON(w, r, &body, decodeOpts{maxBytes: mailAlertBodyMaxBytes}); err != nil || (body.Enabled == nil && body.Sentence == nil) {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	var sentence string
	if body.Sentence != nil {
		clean, err := mailalert.CleanSentence(*body.Sentence)
		if err != nil {
			writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "sentence_too_long"})
			return
		}
		sentence = clean
	}
	answerSwitch(w, "mail_alert", s.mailAlert, func(switchService[MailAlertStatus]) (MailAlertStatus, error) {
		identityID := scopedIdentityID(r.Context())
		var status MailAlertStatus
		if body.Sentence != nil {
			var err error
			if status, err = s.mailAlert.SetSentence(r.Context(), identityID, sentence); err != nil {
				return MailAlertStatus{}, err
			}
		}
		if body.Enabled == nil {
			return status, nil
		}
		return s.mailAlert.SetEnabled(r.Context(), identityID, *body.Enabled)
	})
}
