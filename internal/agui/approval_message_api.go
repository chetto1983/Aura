package agui

import (
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// approval_message_api.go is what the correction of a message in its card needs of the wire: the
// whole texts to start from, the refusal of an edit, and what was edited on every surface that
// shows the call afterwards.

// approvalMessageRoute is the read behind the card's pencil.
const approvalMessageRoute = "GET /api/approvals/{token}/message"

// handleApprovalMessage answers the whole text of each field the caller may change in a message
// that waits for them: the card cuts long ones and drops invisible characters. Anything else is
// 404, whether it is foreign, unknown, decided or no message.
func (s *Server) handleApprovalMessage(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if _, err := uuid.Parse(token); err != nil {
		http.Error(w, "approval not found", http.StatusNotFound)
		return
	}
	if s.approvals == nil || s.toolApprovalCalls == nil {
		http.Error(w, "approvals read not available", http.StatusServiceUnavailable)
		return
	}
	if _, ok := s.ownedPendingApproval(w, r, token); !ok {
		return
	}
	fields, err := s.toolApprovalCalls.PendingMessage(r.Context(), scopedIdentityID(r.Context()), token)
	if errors.Is(err, toolapprovals.ErrUnavailable) {
		http.Error(w, "approval not found or already resolved", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string][]approvaltext.FieldValue{"fields": fields})
}

// ownedPendingApproval is the approval, when the caller has it waiting for them. It writes the
// refusal itself when not: 410 for one that expired, 404 for any other.
//
// Migration 0089 made aura.paused_states fail closed, so a foreign token cannot be told from an
// unknown one, and is not: a caller learns nothing about tokens they do not own.
func (s *Server) ownedPendingApproval(w http.ResponseWriter, r *http.Request, token string) (askuser.Pending, bool) {
	pending, err := s.approvals.GetByTokenForIdentity(r.Context(), token, scopedIdentityID(r.Context()))
	switch {
	case err == nil:
		return pending, true
	case errors.Is(err, askuser.ErrPauseExpired):
		http.Error(w, "approval expired", http.StatusGone)
	case errors.Is(err, askuser.ErrPauseNotFound):
		http.Error(w, "approval not found or already resolved", http.StatusNotFound)
	default:
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
	}
	return askuser.Pending{}, false
}

// maxRefusedFieldRunes bounds the field name an edit's refusal repeats, which the caller wrote.
const maxRefusedFieldRunes = 128

// editRefusal is the 400 of an edit no decision was taken on. Field is absent when the edits as a
// whole are not readable. The value is never repeated.
type editRefusal struct {
	Error  string                   `json:"error"`
	Reason toolapprovals.EditReason `json:"reason"`
	Field  string                   `json:"field,omitempty"`
}

// writeEditRefusal answers err when it is a refused edit, and reports whether it was.
func writeEditRefusal(w http.ResponseWriter, err error) bool {
	refused, ok := errors.AsType[*toolapprovals.EditError](err)
	if !ok {
		return false
	}
	writeJSONStatus(w, http.StatusBadRequest, editRefusal{
		Error: toolapprovals.ErrInvalidEdit.Error(), Reason: refused.Reason,
		Field: utf8cut.EllipsizeRunes(refused.Field, maxRefusedFieldRunes),
	})
	return true
}

// messageEdit is one text the operator changed before a message was sent, as it was sent, shown
// like the card shows it: without invisible characters, and up to the card's 16 KB, OmittedChars
// counting the rest.
type messageEdit struct {
	Name         string `json:"name"`
	Value        string `json:"value"`
	OmittedChars int    `json:"omittedChars,omitempty"`
}

func messageEdits(fields []approvaltext.FieldValue) []messageEdit {
	var edits []messageEdit
	for _, f := range fields {
		whole := approvaltext.VisibleText(f.Value)
		shown := utf8cut.Prefix(whole, approvaltext.MaxGatewayArgsBytes)
		edits = append(edits, messageEdit{Name: f.Name, Value: shown, OmittedChars: utf8.RuneCountInString(whole[len(shown):])})
	}
	return edits
}
