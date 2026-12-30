package agui

import (
	"errors"
	"net/http"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/objectstore"
)

// The title of a document is its file's name without the ending (docs/superpowers/specs/
// 2026-12-27-documents-like-paperless-design.md, section 1.6): changing it renames the file, in the same
// folder, and the fields, the notes and the history go with it. The id is made from the file's key, so the
// document has another one after.

const titleMaxRunes = 200

// The codes a refused title answers, and the one of a title that may have changed. The page says each in
// words (web/src/documents/documentsApi.ts).
const (
	titleEmpty      = "title_empty"
	titleTooLong    = "title_too_long"
	titleCharacters = "title_characters"
	titleDot        = "title_dot"
	titleTaken      = "title_taken"
	titleUnsettled  = "title_unsettled"
)

// registerDocumentTitleRoute serves PUT /api/documents/{id}/title. The mux refuses that pattern beside
// PUT /api/documents/labels/{id}, neither being the more specific of the two.
func (s *Server) registerDocumentTitleRoute(mux *http.ServeMux) {
	title := s.documentsRoute(s.handleDocumentTitle)
	mux.HandleFunc("PUT "+documentsBase+"/{id}/{part}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("part") != "title" {
			http.NotFound(w, r)
			return
		}
		title(w, r)
	})
}

func (s *Server) handleDocumentTitle(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	if s.fileOps == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "files_unavailable"})
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	if !decodeDocumentsBody(w, r, &body) {
		return
	}
	doc, err := store.Document(r.Context(), identityID, r.PathValue("id"))
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	name, refused := titledFile(body.Title, endingOf(doc))
	if refused != "" {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": refused})
		return
	}
	if name == doc.FileName {
		writeJSON(w, map[string]string{"id": doc.ID, "file_name": name})
		return
	}
	key, err := s.fileOps.Rename(r.Context(), identityID, "/"+doc.SourceKey, name)
	if errors.Is(err, assets.ErrDestinationHeld) {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": titleTaken})
		return
	}
	if errors.Is(err, assets.ErrUnsettled) {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": titleUnsettled})
		return
	}
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	id, err := documents.SearchDocumentID(identityID, "s3", strings.TrimPrefix(key, "/"))
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, map[string]string{"id": id, "file_name": name})
}

// titledFile is what a file with this ending is called under title, or the code of what the title cannot be.
// A title is taken as it is or refused: the file manager cleans a name without saying so, and the person
// would find another one than they wrote.
func titledFile(title, ending string) (name, refused string) {
	switch {
	case strings.TrimSpace(title) == "":
		return "", titleEmpty
	case strings.ContainsAny(title, `/\`), hasUnseen(title), title != strings.TrimSpace(title):
		return "", titleCharacters
	case strings.HasPrefix(title, "."):
		return "", titleDot
	case utf8.RuneCountInString(title) > titleMaxRunes:
		return "", titleTooLong
	}
	if cut := len(title) - len(ending); cut > 0 && strings.EqualFold(title[cut:], ending) {
		title = title[:cut]
	}
	name = title + ending
	if !objectstore.KeepsFileName(name) {
		return "", titleTooLong
	}
	return name, ""
}

// endingOf is the ending a document keeps: the one the page hides, or a longer one that says its type
// ("appunti.markdown"), which the page shows.
func endingOf(doc docfields.DocumentDetail) string {
	if ending := fileEnding(doc.FileName); ending != "" || doc.FileType == "other" {
		return ending
	}
	return path.Ext(doc.FileName)
}

// fileEnding is the ending the page leaves out of a title, with its dot, or "": one to five letters and
// digits with a letter among them, so that "n.12" and "v1.2 finale" have none.
func fileEnding(name string) string {
	dot := strings.LastIndexByte(name, '.')
	if dot < 1 || len(name)-dot-1 < 1 || len(name)-dot-1 > 5 {
		return ""
	}
	letter := false
	for _, c := range []byte(strings.ToLower(name[dot+1:])) {
		if c >= 'a' && c <= 'z' {
			letter = true
		} else if c < '0' || c > '9' {
			return ""
		}
	}
	if !letter {
		return ""
	}
	return name[dot:]
}
