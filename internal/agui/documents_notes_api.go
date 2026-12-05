package agui

import (
	"net/http"

	"github.com/chetto1983/aura/internal/docfields"
)

// A document's notes (spec A3), under /api/documents/{id}/notes. The document is the principal's
// own: another identity's id is not found, as on the detail.

func (s *Server) registerDocumentNoteRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+documentsBase+"/{id}/notes", s.documentsRoute(s.handleDocumentNotes))
	mux.HandleFunc("POST "+documentsBase+"/{id}/notes", s.documentsRoute(s.handleDocumentNoteAdd))
	mux.HandleFunc("DELETE "+documentsBase+"/{id}/notes/{noteId}", s.documentsRoute(s.handleDocumentNoteDelete))
}

func (s *Server) handleDocumentNotes(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	notes, err := store.Notes(r.Context(), identityID, r.PathValue("id"))
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, map[string]any{"notes": notes})
}

func (s *Server) handleDocumentNoteAdd(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	var in struct {
		Text string `json:"text"`
	}
	if !decodeDocumentsBody(w, r, &in) {
		return
	}
	note, err := store.AddNote(r.Context(), identityID, r.PathValue("id"), in.Text)
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSONStatus(w, http.StatusCreated, map[string]docfields.Note{"note": note})
}

func (s *Server) handleDocumentNoteDelete(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	writeDocumentsDone(w, store.DeleteNote(r.Context(), identityID, r.PathValue("id"), r.PathValue("noteId")))
}
