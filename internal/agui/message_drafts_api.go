package agui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/google/uuid"
)

type messageDraftRunner interface {
	ListMessageDrafts(context.Context, string) ([]messagedrafts.Draft, error)
	ResolveMessageDraft(context.Context, string, string, json.RawMessage) (runner.MessageDraftResolution, error)
}

// pendingDraftLister is the cross-conversation review read; a runner without it answers 503.
type pendingDraftLister interface {
	ListPendingMessageDraftsForIdentity(ctx context.Context, limit int) ([]messagedrafts.Draft, error)
}

type messageDraftItem struct {
	ID             string               `json:"id"`
	ConversationID string               `json:"conversation_id"`
	Status         messagedrafts.Status `json:"status"`
	Arguments      json.RawMessage      `json:"arguments"`
	EffectiveArgs  json.RawMessage      `json:"effective_arguments,omitempty"`
	ExpiresAt      time.Time            `json:"expires_at"`
	// SendAt is when a scheduled message goes out; absent on one an older version held to send at once.
	SendAt *time.Time `json:"send_at,omitempty"`
}

func projectMessageDraft(draft messagedrafts.Draft) messageDraftItem {
	status := draft.Status
	if status == messagedrafts.StatusPending && !draft.ExpiresAt.After(time.Now()) {
		status = messagedrafts.StatusExpired
	}
	item := messageDraftItem{
		ID: draft.ID, ConversationID: draft.ConversationID,
		Status: status, Arguments: reviewMessageArgs(draft.OriginalArgs), EffectiveArgs: reviewMessageArgs(draft.EffectiveArgs),
		ExpiresAt: draft.ExpiresAt,
	}
	if draft.Scheduled() {
		item.SendAt = &draft.SendAt
	}
	return item
}

// reviewMessageArgs is the stored arguments as one JSON object, {} when they are not one.
func reviewMessageArgs(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(raw, &args) != nil || args == nil {
		return json.RawMessage(`{}`)
	}
	projected, err := json.Marshal(args)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return projected
}

func (s *Server) registerMessageDraftRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/message-drafts", s.handleListMessageDrafts)
	mux.HandleFunc("GET /api/message-drafts/pending", s.handleListPendingMessageDrafts)
	mux.HandleFunc("POST /api/message-drafts/{id}/resolve", s.handleResolveMessageDraft)
}

func (s *Server) handleListMessageDrafts(w http.ResponseWriter, r *http.Request) {
	service, ok := s.run.(messageDraftRunner)
	if !ok {
		http.Error(w, "message review unavailable", http.StatusServiceUnavailable)
		return
	}
	conversationID := r.URL.Query().Get("conversation_id")
	if _, err := uuid.Parse(conversationID); err != nil {
		http.Error(w, "conversation not found", http.StatusNotFound)
		return
	}
	ctx := scopedCtx(r.Context())
	if _, err := s.conv.GetForIdentity(ctx, conversationID, scopedIdentityID(r.Context())); err != nil {
		http.Error(w, "conversation not found", http.StatusNotFound)
		return
	}
	drafts, err := service.ListMessageDrafts(ctx, conversationID)
	if err != nil {
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	writeMessageDrafts(w, drafts)
}

// handleListPendingMessageDrafts answers the caller's drafts waiting for review in every
// conversation, capped by the pauses read like GET /api/approvals.
func (s *Server) handleListPendingMessageDrafts(w http.ResponseWriter, r *http.Request) {
	service, ok := s.run.(pendingDraftLister)
	if !ok {
		http.Error(w, "message review unavailable", http.StatusServiceUnavailable)
		return
	}
	drafts, err := service.ListPendingMessageDraftsForIdentity(scopedCtx(r.Context()), parseApprovalsLimit(r.URL.Query().Get("limit")))
	switch {
	case errors.Is(err, messagedrafts.ErrUnavailable):
		http.Error(w, "message review unavailable", http.StatusServiceUnavailable)
	case err != nil:
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
	default:
		writeMessageDrafts(w, drafts)
	}
}

func writeMessageDrafts(w http.ResponseWriter, drafts []messagedrafts.Draft) {
	items := make([]messageDraftItem, 0, len(drafts))
	for _, draft := range drafts {
		items = append(items, projectMessageDraft(draft))
	}
	writeJSON(w, items)
}

type messageDraftResolveBody struct {
	Action    string          `json:"action"`
	Overrides json.RawMessage `json:"overrides"`
}

func (s *Server) handleResolveMessageDraft(w http.ResponseWriter, r *http.Request) {
	service, ok := s.run.(messageDraftRunner)
	if !ok {
		http.Error(w, "message review unavailable", http.StatusServiceUnavailable)
		return
	}
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		http.Error(w, "message review not found", http.StatusNotFound)
		return
	}
	var body messageDraftResolveBody
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024+1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) ||
		(body.Action != "send" && body.Action != "decline") ||
		(body.Action == "decline" && len(body.Overrides) != 0) {
		http.Error(w, "invalid message review decision", http.StatusBadRequest)
		return
	}
	resolution, err := service.ResolveMessageDraft(scopedCtx(r.Context()), id, body.Action, body.Overrides)
	if err != nil {
		switch {
		case errors.Is(err, messagedrafts.ErrUnavailable):
			http.Error(w, "message review not found or already resolved", http.StatusNotFound)
		case errors.Is(err, messagedrafts.ErrInvalidArgs):
			http.Error(w, "invalid message edits", http.StatusBadRequest)
		case errors.Is(err, runner.ErrThreadBusy):
			http.Error(w, "conversation busy", http.StatusConflict)
		default:
			http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		}
		return
	}
	if resolution.Directive.Outcome == runner.OutcomeContinue {
		s.continueAnswered(r.Context(), resolution.ConversationID, pageGoesFirst)
	}
	writeJSON(w, struct {
		Status    messagedrafts.Status `json:"status"`
		Outcome   string               `json:"outcome"`
		Remaining int                  `json:"remaining"`
	}{Status: resolution.Status, Outcome: outcomeString(resolution.Directive.Outcome), Remaining: resolution.Directive.Remaining})
}
