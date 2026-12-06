package agui

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/chetto1983/aura/internal/mcp"
)

// CRMStageSettings reads and changes the pipeline's stages as the identity in ctx
// (internal/agent/mcptools/crm_stages.go). Relaticle lets only its Admin change them, and an Aura
// administrator is seated Admin on each call, so this route gates nothing itself.
type CRMStageSettings interface {
	Stages(ctx context.Context) (mcp.CRMAnswer, error)
	SetStages(ctx context.Context, change mcp.CRMStageChange) (mcp.CRMAnswer, error)
}

// CRMFieldSettings reads and changes an entity's custom fields as the identity in ctx
// (internal/agent/mcptools/crm_fields.go), with the same containment as the stages.
type CRMFieldSettings interface {
	Fields(ctx context.Context, entity string) (mcp.CRMAnswer, error)
	CreateField(ctx context.Context, entity string, field mcp.CRMFieldCreate) (mcp.CRMAnswer, error)
	UpdateField(ctx context.Context, entity, id string, change mcp.CRMFieldUpdate) (mcp.CRMAnswer, error)
	DeleteField(ctx context.Context, entity, id string) (mcp.CRMAnswer, error)
}

// SetCRMStages wires the stage settings. Until then their routes answer 503.
func (s *Server) SetCRMStages(stages CRMStageSettings) {
	s.crmStages = stages
}

// SetCRMFields wires the field settings. Until then their routes answer 503.
func (s *Server) SetCRMFields(fields CRMFieldSettings) {
	s.crmFields = fields
}

const (
	crmStagesPath = crmBase + "/settings/stages"
	crmFieldsPath = crmBase + "/settings/fields/{entity}"
)

func (s *Server) registerCRMSettingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+crmStagesPath, s.crmRoute(s.handleCRMStages))
	mux.HandleFunc("PUT "+crmStagesPath, s.crmRoute(s.handleCRMSetStages))
	mux.HandleFunc("GET "+crmFieldsPath, s.crmRoute(s.handleCRMFields))
	mux.HandleFunc("POST "+crmFieldsPath, s.crmRoute(s.handleCRMCreateField))
	mux.HandleFunc("PATCH "+crmFieldsPath+"/{id}", s.crmRoute(s.handleCRMUpdateField))
	mux.HandleFunc("DELETE "+crmFieldsPath+"/{id}", s.crmRoute(s.handleCRMDeleteField))
}

func writeCRMSettingsUnwired(w http.ResponseWriter) {
	writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "crm_unavailable"})
}

// decodeCRMSettings reads a settings body strictly; false means the 400 is written.
func decodeCRMSettings(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := strictDecodeJSON(w, r, into, decodeOpts{maxBytes: crmBodyMaxBytes}); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return false
	}
	return true
}

func (s *Server) handleCRMStages(w http.ResponseWriter, r *http.Request) {
	if s.crmStages == nil {
		writeCRMSettingsUnwired(w)
		return
	}
	answer, err := s.crmStages.Stages(r.Context())
	writeCRMSettingsAnswer(w, "stages", answer, err)
}

func (s *Server) handleCRMSetStages(w http.ResponseWriter, r *http.Request) {
	if s.crmStages == nil {
		writeCRMSettingsUnwired(w)
		return
	}
	var change mcp.CRMStageChange
	if !decodeCRMSettings(w, r, &change) {
		return
	}
	answer, err := s.crmStages.SetStages(r.Context(), change)
	writeCRMSettingsAnswer(w, "stages", answer, err)
}

func (s *Server) handleCRMFields(w http.ResponseWriter, r *http.Request) {
	if s.crmFields == nil {
		writeCRMSettingsUnwired(w)
		return
	}
	answer, err := s.crmFields.Fields(r.Context(), r.PathValue("entity"))
	writeCRMSettingsAnswer(w, "fields", answer, err)
}

func (s *Server) handleCRMCreateField(w http.ResponseWriter, r *http.Request) {
	if s.crmFields == nil {
		writeCRMSettingsUnwired(w)
		return
	}
	var field mcp.CRMFieldCreate
	if !decodeCRMSettings(w, r, &field) {
		return
	}
	answer, err := s.crmFields.CreateField(r.Context(), r.PathValue("entity"), field)
	writeCRMSettingsAnswer(w, "fields", answer, err)
}

func (s *Server) handleCRMUpdateField(w http.ResponseWriter, r *http.Request) {
	if s.crmFields == nil {
		writeCRMSettingsUnwired(w)
		return
	}
	var change mcp.CRMFieldUpdate
	if !decodeCRMSettings(w, r, &change) {
		return
	}
	answer, err := s.crmFields.UpdateField(r.Context(), r.PathValue("entity"), r.PathValue("id"), change)
	writeCRMSettingsAnswer(w, "fields", answer, err)
}

func (s *Server) handleCRMDeleteField(w http.ResponseWriter, r *http.Request) {
	if s.crmFields == nil {
		writeCRMSettingsUnwired(w)
		return
	}
	answer, err := s.crmFields.DeleteField(r.Context(), r.PathValue("entity"), r.PathValue("id"))
	writeCRMSettingsAnswer(w, "fields", answer, err)
}

// writeCRMSettingsAnswer passes a list or a field through, a delete as 204, and Relaticle's refusals in the
// cockpit's words: a Member's change is crm_forbidden, a change Relaticle refuses carries its
// reason, a field gone since it was read is not_found.
func writeCRMSettingsAnswer(w http.ResponseWriter, what string, answer mcp.CRMAnswer, err error) {
	if err != nil {
		writeCRMError(w, "settings", what, err)
		return
	}
	switch answer.Status {
	case http.StatusOK, http.StatusCreated:
		writeCRMBody(w, answer)
	case http.StatusNoContent:
		w.WriteHeader(http.StatusNoContent)
	case http.StatusForbidden:
		writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "crm_forbidden"})
	case http.StatusNotFound:
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	case http.StatusUnprocessableEntity:
		var said struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(answer.Body, &said)
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": "crm_refused", "message": said.Message})
	default:
		writeCRMBusy(w, answer)
	}
}
