package agui

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
)

// passwordMinLength is the shortest password a person may choose, by reset or by change.
const passwordMinLength = 8

// ErrWrongCurrentPassword is a change refused because the current password did not verify.
var ErrWrongCurrentPassword = errors.New("agui: the current password does not match")

// PasswordChanger replaces the signed-in identity's password once its current one verifies,
// and clears the admin-set-password marker. It returns ErrWrongCurrentPassword or
// ErrPasswordResetSamePassword for the person's own mistakes; any other error is the
// backend's. cmd/aura implements it over Authula.
type PasswordChanger interface {
	ChangePassword(ctx context.Context, identityID, current, next string) error
}

// SetPasswordChanger wires POST /api/me/password; until wired the route answers 503.
func (s *Server) SetPasswordChanger(c PasswordChanger) { s.passwordChanger = c }

func (s *Server) registerMePasswordRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/me/password", s.handleMePassword)
}

type mePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// handleMePassword changes the caller's own password. The passwords live only in the request
// body: no answer and no log line carries them.
func (s *Server) handleMePassword(w http.ResponseWriter, r *http.Request) {
	if s.passwordChanger == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "password_change_unavailable"})
		return
	}
	identityID := principalFrom(r.Context())
	if identityID == "" {
		writeJSONStatus(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req mePasswordRequest
	r.Body = http.MaxBytesReader(w, r.Body, passwordResetBodyMaxBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.CurrentPassword == "" || len(req.NewPassword) < passwordMinLength {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	err := s.passwordChanger.ChangePassword(r.Context(), identityID, req.CurrentPassword, req.NewPassword)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrWrongCurrentPassword):
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "wrong_current_password"})
	case errors.Is(err, ErrPasswordResetSamePassword):
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "same_password"})
	default:
		slog.Warn("aura auth: password change failed", "identity_id", identityID, "err", err)
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "password_change_unavailable"})
	}
}
