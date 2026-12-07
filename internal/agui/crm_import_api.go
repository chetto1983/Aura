package agui

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/chetto1983/aura/internal/mcp"
)

// CRMUpserts creates or updates a record through Relaticle's REST upsert, matched on the entity's
// unique field (internal/agent/mcptools/crm_upsert.go), as the identity in ctx.
type CRMUpserts interface {
	Upsert(ctx context.Context, entity, value string, args map[string]any) (mcp.CRMAnswer, error)
}

// SetCRMImport wires the import's upsert. Until then the upsert route answers 503.
func (s *Server) SetCRMImport(upserts CRMUpserts) {
	s.crmUpsert = upserts
}

// handleCRMUpsert is one row of an import: the body is a create's fields plus `match`, the value
// of the entity's unique field (a person's email, a company's domain). The field itself is the
// table's, never the browser's.
func (s *Server) handleCRMUpsert(w http.ResponseWriter, r *http.Request) {
	if s.crmUpsert == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "crm_unavailable"})
		return
	}
	args, ok := decodeCRMBody(w, r)
	if !ok {
		return
	}
	var value string
	raw, _ := args["match"].(json.RawMessage)
	if err := json.Unmarshal(raw, &value); err != nil || value == "" {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_body", "message": "match"})
		return
	}
	delete(args, "match")
	entity := r.PathValue("entity")
	answer, err := s.crmUpsert.Upsert(r.Context(), entity, value, args)
	if err != nil {
		writeCRMError(w, entity, "upsert", err)
		return
	}
	writeCRMAnswer(w, answer)
}

// writeCRMAnswer keeps each of Relaticle's answers apart, so the import counts a row as
// created, updated, a duplicate to merge, refused with Relaticle's reason, or to retry.
func writeCRMAnswer(w http.ResponseWriter, answer mcp.CRMAnswer) {
	var said struct {
		Message string   `json:"message"`
		Matches []string `json:"matches"`
	}
	_ = json.Unmarshal(answer.Body, &said)
	switch answer.Status {
	case http.StatusOK, http.StatusCreated:
		writeCRMBody(w, answer)
	case http.StatusConflict:
		writeJSONStatus(w, http.StatusConflict, map[string]any{"error": "crm_duplicates", "message": said.Message, "matches": said.Matches})
	case http.StatusUnprocessableEntity:
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": "crm_refused", "message": said.Message})
	default:
		// 429, or 503 from the lock a concurrent upsert of the same value holds: both say when.
		writeCRMBusy(w, answer)
	}
}

// writeCRMBody passes Relaticle's JSON answer through with its status.
func writeCRMBody(w http.ResponseWriter, answer mcp.CRMAnswer) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(answer.Status)
	_, _ = w.Write(answer.Body)
}

// writeCRMBusy is a busy CRM, with the wait Relaticle named, one second if none.
func writeCRMBusy(w http.ResponseWriter, answer mcp.CRMAnswer) {
	retry := answer.RetryAfter
	if retry == "" {
		retry = "1"
	}
	w.Header().Set("Retry-After", retry)
	writeJSONStatus(w, http.StatusTooManyRequests, map[string]string{"error": "crm_busy"})
}
