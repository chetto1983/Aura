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

// mail_follows_api.go serves the mail follow-ups to the Activity panel and to the messages that tell of
// them in the chat: where each one stands, and the choices Telegram's buttons offer.

type mailFollows interface {
	List(ctx context.Context, identityID string, closedSince time.Time) ([]mailfollow.Follow, error)
	Answer(ctx context.Context, identityID string, id int64, a mailfollow.Action) (mailfollow.Follow, error)
}

// SetMailFollows wires the panel's follow-ups. Until set, their routes answer 503.
func (s *Server) SetMailFollows(f mailFollows) { s.mailFollows = f }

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
	// SentOn is the day the mail was sent and RemindOn the one its deadline is told, in the person's zone.
	SentOn   string `json:"sent_on"`
	RemindOn string `json:"remind_on"`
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
	// All of them: a message stays in the chat however long ago it was written.
	rows, err := s.mailFollows.List(ctx, identityID, time.Time{})
	if err != nil {
		mailFollowFailed(w, identityID, err)
		return
	}
	linked := map[string]bool{}
	out := make([]mailFollowWire, 0, len(rows))
	for _, f := range rows {
		out = append(out, s.mailFollowWire(ctx, identityID, f, linked))
	}
	writeJSON(w, out)
}

// mailFollowWire is f as the cockpit reads it, its deadline in the person's zone. The names are cut as
// the message about it cuts them. Its conversation is named only while it is still the
// person's, and a lookup that fails costs the row that link alone: linked keeps the answer for each one
// already looked up.
func (s *Server) mailFollowWire(ctx context.Context, identityID string, f mailfollow.Follow, linked map[string]bool,
) mailFollowWire {
	zone := f.Deadline.Location()
	wire := mailFollowWire{
		ID: f.ID, State: string(f.State),
		Counterpart: SanitizeString(mailfollow.Name(f.Counterpart)), Subject: SanitizeString(mailfollow.Title(f.Subject)),
		Deadline: f.Deadline.UTC().Format(time.RFC3339), ChangedAt: f.ChangedAt.UTC().Format(time.RFC3339),
		SentOn: f.AnchorAt.In(zone).Format(time.DateOnly), RemindOn: mailfollow.NoticeAt(f.Deadline, zone).Format(time.DateOnly),
	}
	if f.Origin == "" {
		return wire
	}
	there, known := linked[f.Origin]
	if !known {
		_, err := s.conv.GetForIdentity(ctx, f.Origin, identityID)
		if err != nil && !errors.Is(err, conversations.ErrConversationNotFound) {
			slog.Warn("agui: a follow-up's conversation could not be looked up", "follow_id", f.ID)
		}
		there = err == nil
		linked[f.Origin] = there
	}
	if there {
		wire.Origin = &f.Origin
	}
	return wire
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
	writeJSON(w, s.mailFollowWire(ctx, identityID, f, map[string]bool{}))
}

// mailFollowFailed logs the cause, a store error that names no mail, and answers 500 without it.
func mailFollowFailed(w http.ResponseWriter, identityID string, err error) {
	slog.Warn("agui: the mail follow-ups failed", "identity_id", identityID, "err", sanitizeErr(err))
	http.Error(w, "mail follow-ups failed", http.StatusInternalServerError)
}
