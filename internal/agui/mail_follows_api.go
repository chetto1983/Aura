package agui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/mailfollow"
)

// mail_follows_api.go serves the Activity panel's mail follow-ups: what still waits on an answer,
// and the choices Telegram's buttons offer.

type mailFollows interface {
	List(ctx context.Context, identityID string, closedSince time.Time) ([]mailfollow.Follow, error)
	Answer(ctx context.Context, identityID string, id int64, a mailfollow.Action) (mailfollow.Follow, error)
}

// SetMailFollows wires the panel's follow-ups. Until set, their routes answer 503.
func (s *Server) SetMailFollows(f mailFollows) { s.mailFollows = f }

// mailFollowShown is how long an answered or undelivered follow-up stays in the panel.
const mailFollowShown = 3 * 24 * time.Hour

var mailFollowActions = map[string]mailfollow.Action{
	"drop":     mailfollow.ActionDrop,
	"later":    mailfollow.ActionLater,
	"continue": mailfollow.ActionContinue,
}

type mailFollowWire struct {
	ID          int64   `json:"id"`
	State       string  `json:"state"`
	Counterpart string  `json:"counterpart"`
	Subject     string  `json:"subject"`
	Deadline    string  `json:"deadline"`
	ChangedAt   string  `json:"changed_at"`
	Origin      *string `json:"conversation_id"`
}

func (s *Server) registerMailFollowRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/mail-follows", s.handleListMailFollows)
	mux.HandleFunc("POST /api/mail-follows/{id}/answer", s.handleAnswerMailFollow)
}

func (s *Server) handleListMailFollows(w http.ResponseWriter, r *http.Request) {
	if s.mailFollows == nil {
		http.Error(w, "mail follow-ups unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, identityID := scopedCtx(r.Context()), scopedIdentityID(r.Context())
	// The store's window would also drop an expired row, which waits for a choice however old it is.
	rows, err := s.mailFollows.List(ctx, identityID, time.Time{})
	if err != nil {
		mailFollowFailed(w, identityID, err)
		return
	}
	shownSince := time.Now().Add(-mailFollowShown)
	linked := map[string]bool{}
	out := make([]mailFollowWire, 0, len(rows))
	for _, f := range rows {
		if !mailFollowListed(f, shownSince) {
			continue
		}
		wire, err := s.mailFollowWire(ctx, identityID, f, linked)
		if err != nil {
			mailFollowFailed(w, identityID, err)
			return
		}
		out = append(out, wire)
	}
	writeJSON(w, out)
}

func mailFollowListed(f mailfollow.Follow, shownSince time.Time) bool {
	switch f.State {
	case mailfollow.StateOpen, mailfollow.StateExpired:
		return true
	case mailfollow.StateAnswered, mailfollow.StateUndelivered:
		return f.ChangedAt.After(shownSince)
	default:
		return false
	}
}

// mailFollowWire is f as the panel reads it. Its conversation is named only while it is still the
// person's: linked keeps the answer for each one already looked up.
func (s *Server) mailFollowWire(ctx context.Context, identityID string, f mailfollow.Follow, linked map[string]bool,
) (mailFollowWire, error) {
	wire := mailFollowWire{
		ID: f.ID, State: string(f.State),
		Counterpart: SanitizeString(f.Counterpart), Subject: SanitizeString(f.Subject),
		Deadline: f.Deadline.UTC().Format(time.RFC3339), ChangedAt: f.ChangedAt.UTC().Format(time.RFC3339),
	}
	if f.Origin == "" {
		return wire, nil
	}
	there, known := linked[f.Origin]
	if !known {
		_, err := s.conv.GetForIdentity(ctx, f.Origin, identityID)
		if err != nil && !errors.Is(err, conversations.ErrConversationNotFound) {
			return mailFollowWire{}, err
		}
		there = err == nil
		linked[f.Origin] = there
	}
	if there {
		wire.Origin = &f.Origin
	}
	return wire, nil
}

func (s *Server) handleAnswerMailFollow(w http.ResponseWriter, r *http.Request) {
	if s.mailFollows == nil {
		http.Error(w, "mail follow-ups unavailable", http.StatusServiceUnavailable)
		return
	}
	raw := r.PathValue("id")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
		http.Error(w, "invalid follow-up number", http.StatusBadRequest)
		return
	}
	var body struct {
		Action string `json:"action"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	action, known := mailFollowActions[body.Action]
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) || !known {
		http.Error(w, "invalid follow-up answer", http.StatusBadRequest)
		return
	}
	ctx, identityID := scopedCtx(r.Context()), scopedIdentityID(r.Context())
	f, err := s.mailFollows.Answer(ctx, identityID, id, action)
	switch {
	case errors.Is(err, mailfollow.ErrUnknown):
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "Non più disponibile"})
		return
	case err != nil:
		mailFollowFailed(w, identityID, err)
		return
	}
	wire, err := s.mailFollowWire(ctx, identityID, f, map[string]bool{})
	if err != nil {
		mailFollowFailed(w, identityID, err)
		return
	}
	writeJSON(w, wire)
}

// mailFollowFailed logs the cause, a store error that names no mail, and answers 500 without it.
func mailFollowFailed(w http.ResponseWriter, identityID string, err error) {
	slog.Warn("agui: the mail follow-ups failed", "identity_id", identityID, "err", sanitizeErr(err))
	http.Error(w, "mail follow-ups failed", http.StatusInternalServerError)
}
