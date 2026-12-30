package agui

import (
	"context"
	"net/http"
	"slices"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/docfields/rules"
)

// The operator's lists (types, counterparties, tags, each label with its matching rule) and the
// custom fields, under /api/documents.

func (s *Server) registerDocumentListRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+documentsBase+"/labels", s.documentsRoute(s.handleLabels))
	mux.HandleFunc("POST "+documentsBase+"/labels", s.documentsRoute(s.handleLabelSave))
	mux.HandleFunc("PUT "+documentsBase+"/labels/{id}", s.documentsRoute(s.handleLabelSave))
	mux.HandleFunc("DELETE "+documentsBase+"/labels/{id}", s.documentsRoute(s.handleLabelDelete))
	mux.HandleFunc("GET "+documentsBase+"/custom-fields", s.documentsRoute(s.handleCustomFields))
	mux.HandleFunc("POST "+documentsBase+"/custom-fields", s.documentsRoute(s.handleCustomFieldSave))
	mux.HandleFunc("PUT "+documentsBase+"/custom-fields/{id}", s.documentsRoute(s.handleCustomFieldSave))
	mux.HandleFunc("DELETE "+documentsBase+"/custom-fields/{id}", s.documentsRoute(s.handleCustomFieldDelete))
}

func (s *Server) handleLabels(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	labels, err := store.Labels(r.Context(), identityID, docfields.Kind(r.URL.Query().Get("kind")))
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, map[string]any{"labels": labels})
}

// handleLabelSave creates a label (POST) or updates the one the path names (PUT): the path's id
// wins over any in the body. A label that carries a rule runs it over the whole library before
// answering, as saving a rule does (spec decision 3), and the answer says what it suggested.
func (s *Server) handleLabelSave(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	var in docfields.Label
	if !decodeDocumentsBody(w, r, &in) {
		return
	}
	in.ID = r.PathValue("id")
	was, err := readLabel(r.Context(), store, identityID, in.ID)
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	saved, err := store.SaveLabel(r.Context(), identityID, in)
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	var ran docfields.PassResult
	if saved.Algorithm != "" && saved.Algorithm != rules.None {
		ran, err = store.RunRule(r.Context(), identityID, saved.ID)
	}
	// The label is saved also when its rule fails.
	if changed, read := changeOfKind[saved.Kind]; read && changesReading(was, saved) {
		s.lookAgain(r.Context(), identityID, changed)
	}
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, map[string]any{"label": saved, "suggested": ran.Suggested})
}

func (s *Server) handleLabelDelete(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	was, err := readLabel(r.Context(), store, identityID, r.PathValue("id"))
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	if err := store.DeleteLabel(r.Context(), identityID, r.PathValue("id")); err != nil {
		writeDocumentsError(w, err)
		return
	}
	if was.ID != "" {
		s.lookAgain(r.Context(), identityID, changeOfKind[was.Kind])
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// changeOfKind is what a change of a list is to the papers. A correspondent is read on each paper, and
// not chosen from a list.
var changeOfKind = map[docfields.Kind]docfields.Change{
	docfields.KindType: docfields.ChangedTypes, docfields.KindTag: docfields.ChangedTags,
}

// readLabel is the type or the tag of an id, or no label.
func readLabel(ctx context.Context, store documentsStore, identityID, id string) (docfields.Label, error) {
	if id == "" {
		return docfields.Label{}, nil
	}
	for kind := range changeOfKind {
		labels, err := store.Labels(ctx, identityID, kind)
		if err != nil {
			return docfields.Label{}, err
		}
		if i := slices.IndexFunc(labels, func(l docfields.Label) bool { return l.ID == id }); i >= 0 {
			return labels[i], nil
		}
	}
	return docfields.Label{}, nil
}

// changesReading reports whether the papers may read otherwise after a label was saved: its name is new,
// or its rule is, which runs over them.
func changesReading(was, saved docfields.Label) bool {
	runs := saved.Algorithm != "" && saved.Algorithm != rules.None
	return was.Name != saved.Name || was.Kind != saved.Kind || runs &&
		(was.Algorithm != saved.Algorithm || was.Pattern != saved.Pattern || was.CaseInsensitive != saved.CaseInsensitive)
}

func (s *Server) handleCustomFields(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	fields, err := store.CustomFields(r.Context(), identityID)
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, map[string]any{"fields": fields})
}

func (s *Server) handleCustomFieldSave(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	var in docfields.CustomField
	if !decodeDocumentsBody(w, r, &in) {
		return
	}
	in.ID = r.PathValue("id")
	saved, err := store.SaveCustomField(r.Context(), identityID, in)
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, saved)
}

func (s *Server) handleCustomFieldDelete(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	writeDocumentsDone(w, store.DeleteCustomField(r.Context(), identityID, r.PathValue("id")))
}
