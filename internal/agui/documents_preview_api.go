package agui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/objectstore"
)

type documentPreviewer interface {
	Preview(ctx context.Context, identityID, fileName, contentHash string, open documents.PreviewSource) (documents.Picture, error)
}
type documentIngestionReader interface {
	IngestState(context.Context, string) (*arcadedb.IngestState, error)
}

// SetDocumentPreviewer wires native previews; originals retain their existing full viewers.
func (s *Server) SetDocumentPreviewer(provider documentPreviewer) { s.documentPreviews = provider }

// SetDocumentIngestionReader wires the reconciler's existing tenant-scoped status read.
func (s *Server) SetDocumentIngestionReader(reader documentIngestionReader) {
	s.documentIngestion = reader
}

func (s *Server) registerDocumentPreviewRoutes(mux *http.ServeMux) {
	thumbnail := s.documentsRoute(s.handleDocumentThumbnail)
	mux.HandleFunc("GET "+documentsBase+"/{id}/thumbnail", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		thumbnail(w, r)
	})
	mux.HandleFunc("GET "+documentsBase+"/ingestion", s.handleDocumentIngestion)
}

func (s *Server) handleDocumentThumbnail(w http.ResponseWriter, r *http.Request, store documentsStore, identityID string) {
	if s.documentPreviews == nil || s.fileObjects == nil {
		writePreviewError(w, documents.ErrPreviewUnavailable)
		return
	}
	// Its row alone: a page of cards asks for them all at every visit, and is mostly told that nothing
	// changed.
	file, err := store.DocumentFile(r.Context(), identityID, r.PathValue("id"))
	if err != nil {
		writeDocumentsError(w, err)
		return
	}
	if file.SourceKey == "" {
		writeDocumentsError(w, docfields.ErrNotFound)
		return
	}
	// The key of the kept picture names one drawing of one content, so it is the ETag too.
	etag := strconv.Quote(objectstore.DocumentPreviewKey(file.RawSHA256))
	if file.RawSHA256 != "" && strings.Contains(r.Header.Get("If-None-Match"), etag) {
		allowPictureCopy(w, etag)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	// The picture may wait for its turn behind a page of others.
	ctx, stop := s.untilShutdown(r.Context())
	defer stop()
	picture, err := s.documentPreviews.Preview(ctx, identityID, file.FileName, file.RawSHA256,
		DocumentPreviewSource(s.fileObjects, identityID, file.SourceKey))
	if err != nil {
		writePreviewError(w, err)
		return
	}
	if picture.Exact {
		allowPictureCopy(w, etag)
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(picture.PNG)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(picture.PNG)
}

// DocumentPreviewSource opens the document a picture is drawn from in its owner's own bucket.
func DocumentPreviewSource(files FileObjectOpener, identityID, key string) documents.PreviewSource {
	return func(ctx context.Context) (io.ReadCloser, int64, error) {
		object, attrs, err := files.OpenSeekable(ctx, identityID, key)
		if err != nil {
			return nil, 0, err
		}
		return object, attrs.SizeBytes, nil
	}
}

// allowPictureCopy lets the browser hold the picture and ask before each use of it. Every use is so
// answered by the session and the library of whoever is asking: a copy left behind by a sign-out, or
// by another person on the same browser, is not shown.
func allowPictureCopy(w http.ResponseWriter, etag string) {
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", etag)
}

func writePreviewError(w http.ResponseWriter, err error) {
	status, code := http.StatusInternalServerError, "thumbnail_failed"
	switch {
	case errors.Is(err, documents.ErrPreviewUnavailable):
		status, code = http.StatusServiceUnavailable, "thumbnail_unavailable"
	case errors.Is(err, context.DeadlineExceeded):
		status, code = http.StatusGatewayTimeout, "thumbnail_timeout"
	case errors.Is(err, context.Canceled):
		status, code = http.StatusRequestTimeout, "thumbnail_cancelled"
	case objectstore.IsNotFound(err):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, documents.ErrPreviewUnsupported):
		status, code = http.StatusUnsupportedMediaType, "thumbnail_unsupported"
	case errors.Is(err, documents.ErrPreviewTooLarge):
		status, code = http.StatusRequestEntityTooLarge, "thumbnail_too_large"
	case errors.Is(err, documents.ErrPreviewInvalid):
		status, code = http.StatusUnprocessableEntity, "thumbnail_invalid"
	}
	writeJSONStatus(w, status, map[string]string{"error": code})
}

func (s *Server) handleDocumentIngestion(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if s.documentIngestion == nil || s.documents == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "documents_unavailable"})
		return
	}
	identityID := scopedIdentityID(r.Context())
	state, err := s.documentIngestion.IngestState(r.Context(), identityID)
	fieldsAt := ""
	if err == nil {
		fieldsAt, err = s.documents.FieldsChangedAt(r.Context(), identityID)
	}
	if err != nil {
		writeJSONStatus(w, http.StatusInternalServerError, map[string]string{"error": "ingestion_unavailable"})
		return
	}
	writeJSON(w, map[string]any{"indexing": state, "fields_at": fieldsAt})
}
