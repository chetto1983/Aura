package agui

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/docfields"
)

// documents_api.go serves the Documenti view (docs/superpowers/specs/2026-10-18-document-fields-
// design.md, decision 4): the library with its fields, one document's detail and history, and the
// operator's edits. The library is the authenticated principal's own, so no route takes an
// identity, and a document is named by the id document_search returns too.

const documentsBase = "/api/documents"

// documentsBodyMaxBytes bounds a request body: a bulk selection by ids carries at most a library's
// worth of them.
const documentsBodyMaxBytes = 2 << 20

// documentsStore is the seam over *docfields.Store, declared at the consumer.
type documentsStore interface {
	List(ctx context.Context, identityID string, q docfields.ListQuery) (docfields.ListResult, error)
	Select(ctx context.Context, identityID string, q docfields.ListQuery, exclude []string) ([]string, error)
	Document(ctx context.Context, identityID, documentID string) (docfields.DocumentDetail, error)
	Neighbors(ctx context.Context, identityID, documentID string, q docfields.ListQuery) (docfields.Neighbors, error)
	Similar(ctx context.Context, identityID, documentID string) (docfields.Similar, error)
	Notes(ctx context.Context, identityID, documentID string) ([]docfields.Note, error)
	AddNote(ctx context.Context, identityID, documentID, text string) (docfields.Note, error)
	DeleteNote(ctx context.Context, identityID, documentID, noteID string) error
	TrashList(ctx context.Context, identityID string) ([]docfields.TrashedDocument, error)
	ApplyToDocuments(ctx context.Context, identityID string, documentIDs []string, d docfields.Diff) error
	ReviewDocument(ctx context.Context, identityID, documentID string, shown []docfields.ValueRef) (confirmed bool, err error)
	LookAgain(ctx context.Context, identityID string, changed docfields.Change) error
	FillState(ctx context.Context, identityID string, countWaiting bool) (docfields.FillState, error)
	FillBefore(ctx context.Context, identityID string) error
	DismissCompanyLine(ctx context.Context, identityID string) error
	FieldsChangedAt(ctx context.Context, identityID string) (string, error)
	Labels(ctx context.Context, identityID string, kind docfields.Kind) ([]docfields.Label, error)
	SaveLabel(ctx context.Context, identityID string, in docfields.Label) (docfields.Label, error)
	DeleteLabel(ctx context.Context, identityID, id string) error
	RunRule(ctx context.Context, identityID, labelID string) (docfields.PassResult, error)
	CustomFields(ctx context.Context, identityID string) ([]docfields.CustomField, error)
	SaveCustomField(ctx context.Context, identityID string, in docfields.CustomField) (docfields.CustomField, error)
	DeleteCustomField(ctx context.Context, identityID, id string) error
}

// SetDocumentFieldsStore wires the Documenti view. Until set, its routes answer 503.
func (s *Server) SetDocumentFieldsStore(store documentsStore) { s.documents = store }

func (s *Server) registerDocumentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+documentsBase, s.documentsRoute(s.handleDocumentsList))
	mux.HandleFunc("POST "+documentsBase+"/bulk", s.documentsRoute(s.handleDocumentsBulk))
	mux.HandleFunc("GET "+documentsBase+"/{id}", s.documentsRoute(s.handleDocument))
	mux.HandleFunc("GET "+documentsBase+"/{id}/neighbors", s.documentsRoute(s.handleDocumentNeighbors))
	mux.HandleFunc("GET "+documentsBase+"/{id}/similar", s.documentsRoute(s.handleDocumentSimilar))
	mux.HandleFunc("PATCH "+documentsBase+"/{id}", s.documentsRoute(s.handleDocumentPatch))
	mux.HandleFunc("POST "+documentsBase+"/{id}/review", s.documentsRoute(s.handleDocumentReview))
	s.registerDocumentListRoutes(mux)
	s.registerDocumentFillRoutes(mux)
	s.registerDocumentWorkspaceRoutes(mux)
	s.registerDocumentPreviewRoutes(mux)
	s.registerDocumentNoteRoutes(mux)
	s.registerDocumentTrashRoutes(mux)
	s.registerDocumentTitleRoute(mux)
}

// documentsHandler is a Documenti route with the store checked and the caller's identity resolved.
type documentsHandler func(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string)

func (s *Server) documentsRoute(h documentsHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.documents == nil {
			writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "documents_unavailable"})
			return
		}
		h(w, r, s.documents, scopedIdentityID(r.Context()))
	}
}

// documentsFilter is the library filter, as the list's query parameters carry it and as a bulk
// selection's body does. Values are label ids: the view picks them from the operator's lists. The
// _not lists exclude, and unassigned names the fields that must hold nothing.
type documentsFilter struct {
	Type              []string                 `json:"type"`
	Counterparty      []string                 `json:"counterparty"`
	Tags              []string                 `json:"tags"`
	TypeNot           []string                 `json:"type_not"`
	CounterpartyNot   []string                 `json:"counterparty_not"`
	TagsNot           []string                 `json:"tags_not"`
	Unassigned        []string                 `json:"unassigned"`
	TagsMode          string                   `json:"tags_mode"`
	DateFrom          string                   `json:"date_from"`
	DateTo            string                   `json:"date_to"`
	Search            string                   `json:"q"`
	Note              string                   `json:"note"`
	IncludeUnreviewed *bool                    `json:"include_unreviewed"`
	NeedsReview       bool                     `json:"needs_review"`
	Duplicates        bool                     `json:"duplicates"`
	SearchMode        string                   `json:"search_mode"`
	FileType          string                   `json:"file_type"`
	Inbox             bool                     `json:"inbox"`
	SourceKeys        []string                 `json:"source_key"`
	Custom            []docfields.CustomFilter `json:"custom"`
}

func (f documentsFilter) query() docfields.ListQuery {
	return docfields.ListQuery{
		Fields: arcadedb.FieldFilter{
			Types: f.Type, Counterparties: f.Counterparty, Tags: f.Tags, TagsAll: f.TagsMode == "all",
			DateFrom: f.DateFrom, DateTo: f.DateTo, IncludeUnreviewed: f.IncludeUnreviewed == nil || *f.IncludeUnreviewed,
		},
		Exclude:        arcadedb.FieldFilter{Types: f.TypeNot, Counterparties: f.CounterpartyNot, Tags: f.TagsNot},
		Unassigned:     f.Unassigned,
		Search:         f.Search,
		Note:           f.Note,
		NeedsReview:    f.NeedsReview,
		DuplicatesOnly: f.Duplicates,
		SearchMode:     f.SearchMode,
		FileType:       docfields.NormalizeFileType(f.FileType),
		Inbox:          f.Inbox,
		SourceKeys:     f.SourceKeys,
		Custom:         f.Custom,
	}
}

// listQuery reads the list's query parameters, answering a 400 when they name no list.
func listQuery(w http.ResponseWriter, r *http.Request) (docfields.ListQuery, bool) {
	q, err := docfields.ParseListQuery(r.URL.Query())
	if err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_query"})
	}
	return q, err == nil
}

func (s *Server) handleDocumentsList(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	result, err := store.List(r.Context(), identityID, q)
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, documentsAnswer(q.Counts, result))
}

// documentsAnswer carries what the request counted and nothing else: a total or facets it did not
// ask for would read as a zero.
func documentsAnswer(mode docfields.CountMode, result docfields.ListResult) any {
	switch mode {
	case docfields.CountNone:
		return map[string]any{"rows": result.Rows}
	case docfields.CountTotal, docfields.CountOnly:
		return map[string]any{"rows": result.Rows, "total": result.Total}
	}
	return result
}

func (s *Server) handleDocument(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	detail, err := store.Document(r.Context(), identityID, r.PathValue("id"))
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, detail)
}

// handleDocumentNeighbors finds the document in the list its query names, as the list reads that
// query: the answer is {} when the list no longer holds it.
func (s *Server) handleDocumentNeighbors(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	neighbors, err := store.Neighbors(r.Context(), identityID, r.PathValue("id"), q)
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, neighbors)
}

func (s *Server) handleDocumentSimilar(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	similar, err := store.Similar(r.Context(), identityID, r.PathValue("id"))
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, similar)
}

func (s *Server) handleDocumentPatch(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	var diff docfields.Diff
	if !decodeDocumentsBody(w, r, &diff) {
		return
	}
	diff.OwnPage = true
	writeDocumentsDone(w, store.ApplyToDocuments(r.Context(), identityID, []string{r.PathValue("id")}, diff))
}

// handleDocumentReview confirms what the page showed, and says whether the document is confirmed: a value
// that changed meanwhile is not, and keeps it to be checked.
func (s *Server) handleDocumentReview(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	var body struct {
		Shown []docfields.ValueRef `json:"shown"`
	}
	if !decodeDocumentsBody(w, r, &body) {
		return
	}
	if body.Shown == nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid", "message": "say which values were shown"})
		return
	}
	confirmed, err := store.ReviewDocument(r.Context(), identityID, r.PathValue("id"), body.Shown)
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true, "confirmed": confirmed})
}

// lookAgainTimeout is what a database that does not answer may add to the save of a label or a profile.
const lookAgainTimeout = 5 * time.Second

// lookAgain makes the papers that wait to be checked due again. What the person changed is saved by then:
// a page closed meanwhile does not stop it, and a failure is logged and not answered.
func (s *Server) lookAgain(ctx context.Context, identityID string, changed docfields.Change) {
	if s.documents == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookAgainTimeout)
	defer cancel()
	if err := s.documents.LookAgain(ctx, identityID, changed); err != nil {
		slog.Warn("documents are not looked at again", "identity", identityID, "changed", changed, "err", sanitizeErr(err))
	}
}

// decodeDocumentsBody is the write boundary every Documenti route crosses: JSON only, and no
// field the route does not declare.
func decodeDocumentsBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := strictDecodeJSON(w, r, v, decodeOpts{maxBytes: documentsBodyMaxBytes}); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return false
	}
	return true
}

func writeDocumentsDone(w http.ResponseWriter, err error) {
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// writeDocumentsError answers a store error. Another identity's document is ErrNotFound, never a
// 403: it lives in another database, and the answer must not tell the two apart.
func writeDocumentsError(w http.ResponseWriter, err error) {
	status, code := http.StatusInternalServerError, "internal"
	switch {
	case errors.Is(err, docfields.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, docfields.ErrNameTaken):
		status, code = http.StatusBadRequest, "name_taken"
	case errors.Is(err, docfields.ErrInvalid):
		status, code = http.StatusBadRequest, "invalid"
	case errors.Is(err, assets.ErrRestoreTaken), errors.Is(err, assets.ErrDestinationHeld):
		status, code = http.StatusConflict, "conflict"
	}
	writeJSONStatus(w, status, map[string]string{"error": code, "message": sanitizeErr(err)})
}
