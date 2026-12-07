package agui

import (
	"context"
	"net/http"

	"github.com/chetto1983/aura/internal/docfields"
)

// The trash (spec A4): a deleted document waits there, out of every search, until it is restored
// or its purge time comes. The documents are the principal's own, as everywhere under
// /api/documents.

// documentsTrash is the seam over *assets.Browser, which moves the bytes, the asset rows and the
// record together.
type documentsTrash interface {
	TrashKey(ctx context.Context, identityID, key string) (docfields.TrashedDocument, error)
	Restore(ctx context.Context, identityID, recordID string) (string, error)
	Purge(ctx context.Context, identityID, recordID string) error
}

// SetDocumentsTrash wires the trash. Until set, its routes answer 503.
func (s *Server) SetDocumentsTrash(trash documentsTrash) { s.documentsTrash = trash }

func (s *Server) registerDocumentTrashRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST "+documentsBase+"/{id}/trash", s.trashRoute(s.handleDocumentTrash))
	mux.HandleFunc("GET "+documentsBase+"/trash", s.documentsRoute(s.handleTrashList))
	mux.HandleFunc("POST "+documentsBase+"/trash/{recordId}/restore", s.trashRoute(s.handleTrashRestore))
	mux.HandleFunc("DELETE "+documentsBase+"/trash/{recordId}", s.trashRoute(s.handleTrashPurge))
}

type trashHandler func(w http.ResponseWriter, r *http.Request, store documentsStore, trash documentsTrash, identityID string)

func (s *Server) trashRoute(h trashHandler) http.HandlerFunc {
	return s.documentsRoute(func(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
		if s.documentsTrash == nil {
			writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "trash_unavailable"})
			return
		}
		h(w, r, store, s.documentsTrash, identityID)
	})
}

func (s *Server) handleDocumentTrash(w http.ResponseWriter, r *http.Request, store documentsStore, trash documentsTrash, identityID string) {
	doc, err := store.Document(r.Context(), identityID, r.PathValue("id"))
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	trashed, err := trash.TrashKey(r.Context(), identityID, doc.SourceKey)
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, map[string]docfields.TrashedDocument{"trashed": trashed})
}

func (s *Server) handleTrashList(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	trashed, err := store.TrashList(r.Context(), identityID)
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, map[string]any{"documents": trashed})
}

func (s *Server) handleTrashRestore(w http.ResponseWriter, r *http.Request, _ documentsStore, trash documentsTrash, identityID string) {
	key, err := trash.Restore(r.Context(), identityID, r.PathValue("recordId"))
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	// The document is back under key; it is in the library again once the ingest's next scan
	// indexes it.
	writeJSON(w, map[string]string{"source_key": key})
}

func (s *Server) handleTrashPurge(w http.ResponseWriter, r *http.Request, _ documentsStore, trash documentsTrash, identityID string) {
	writeDocumentsDone(w, trash.Purge(r.Context(), identityID, r.PathValue("recordId")))
}
