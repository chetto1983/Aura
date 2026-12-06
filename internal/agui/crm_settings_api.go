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

// SetCRMStages wires the stage settings. Until then their routes answer 503.
func (s *Server) SetCRMStages(stages CRMStageSettings) {
	s.crmStages = stages
}

const crmStagesPath = crmBase + "/settings/stages"

func (s *Server) registerCRMSettingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+crmStagesPath, s.crmRoute(s.handleCRMStages))
	mux.HandleFunc("PUT "+crmStagesPath, s.crmRoute(s.handleCRMSetStages))
}

func (s *Server) handleCRMStages(w http.ResponseWriter, r *http.Request) {
	if s.crmStages == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "crm_unavailable"})
		return
	}
	answer, err := s.crmStages.Stages(r.Context())
	writeCRMStagesAnswer(w, answer, err)
}

func (s *Server) handleCRMSetStages(w http.ResponseWriter, r *http.Request) {
	if s.crmStages == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "crm_unavailable"})
		return
	}
	var change mcp.CRMStageChange
	if err := strictDecodeJSON(w, r, &change, decodeOpts{maxBytes: crmBodyMaxBytes}); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	answer, err := s.crmStages.SetStages(r.Context(), change)
	writeCRMStagesAnswer(w, answer, err)
}

// writeCRMStagesAnswer passes the list through, and Relaticle's refusals in the cockpit's words:
// a Member's change is crm_forbidden, a change Relaticle refuses carries its reason.
func writeCRMStagesAnswer(w http.ResponseWriter, answer mcp.CRMAnswer, err error) {
	if err != nil {
		writeCRMError(w, "opportunities", "stages", err)
		return
	}
	switch answer.Status {
	case http.StatusOK:
		writeCRMBody(w, answer)
	case http.StatusForbidden:
		writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "crm_forbidden"})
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
