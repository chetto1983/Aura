package agui

import (
	"net/http"
	"strings"
)

// documents_fill_api.go serves the two lines over the person's documents (docs/superpowers/specs/
// 2026-12-27-documents-like-paperless-design.md, sections 2.5 and 2.11): the papers from before that
// are still empty, and a company missing from the profile.

const documentsFillBase = documentsBase + "/fill"

func (s *Server) registerDocumentFillRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+documentsFillBase, s.documentsRoute(s.handleDocumentsFill))
	mux.HandleFunc("POST "+documentsFillBase+"/before", s.documentsRoute(s.handleDocumentsFillBefore))
	mux.HandleFunc("POST "+documentsFillBase+"/company-line", s.documentsRoute(s.handleDocumentsCompanyLine))
}

func (s *Server) handleDocumentsFill(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	state, err := store.FillState(r.Context(), identityID)
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	needsCompany := false
	if s.profiles != nil && state.Waiting > 0 && !state.CompanyLineDismissed {
		answers, _, err := s.profiles.Load(r.Context(), identityID)
		if err != nil {
			writeDocumentsError(w, err)
			return
		}
		// Separators alone name no firm.
		needsCompany = strings.Trim(answers.Company, " ,;") == ""
	}
	writeJSON(w, map[string]any{"before": state.Before, "needs_company": needsCompany})
}

func (s *Server) handleDocumentsFillBefore(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	writeDocumentsDone(w, store.FillBefore(r.Context(), identityID))
}

func (s *Server) handleDocumentsCompanyLine(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	writeDocumentsDone(w, store.DismissCompanyLine(r.Context(), identityID))
}
