package agui

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
)

type previewDocumentsStore struct{ fakeDocumentsStore }

func (f *previewDocumentsStore) DocumentFile(_ context.Context, identity, id string) (docfields.DocumentRow, error) {
	if id != identity {
		return docfields.DocumentRow{}, docfields.ErrNotFound
	}
	return docfields.DocumentRow{ID: id, SourceKey: "same.png", FileName: "same.png", SizeBytes: 99999999, RawSHA256: "same-version"}, nil
}

// Document reads the whole library for the paper's copies: a picture must not ask for it.
func (f *previewDocumentsStore) Document(context.Context, string, string) (docfields.DocumentDetail, error) {
	return docfields.DocumentDetail{}, errors.New("a picture asked for the whole document")
}

type apiPreviewer struct {
	err                  error
	inexact              bool
	calls                int
	identity, name, hash string
	size                 int64
}

func (p *apiPreviewer) Preview(ctx context.Context, owner, name, hash string, open documents.PreviewSource) (documents.Picture, error) {
	p.calls++
	p.identity, p.name, p.hash = owner, name, hash
	if p.err != nil {
		return documents.Picture{}, p.err
	}
	body, size, err := open(ctx)
	if err != nil {
		return documents.Picture{}, err
	}
	defer body.Close()
	p.size = size
	png, err := io.ReadAll(body)
	return documents.Picture{PNG: png, Exact: !p.inexact}, err
}
func TestDocumentThumbnailScopesLookupAndSource(t *testing.T) {
	opener := &fakeFileOpener{body: "tenant one", mime: "text/html"}
	p := &apiPreviewer{}
	s := documentsServer(&previewDocumentsStore{})
	s.SetFileOpener(opener)
	s.SetDocumentPreviewer(p)
	for _, id := range []string{"missing", policyOther} {
		rec := policyRequest(t, s, "GET", "/api/documents/"+id+"/thumbnail", "", documentsOwner)
		if rec.Code != 404 || opener.key != "" || p.calls != 0 {
			t.Fatalf("foreign/missing=%d opened=%q asked %d", rec.Code, opener.key, p.calls)
		}
	}
	for _, owner := range []string{documentsOwner, policyOther} {
		opener.body = owner
		rec := policyRequest(t, s, "GET", "/api/documents/"+owner+"/thumbnail?v=same-version&url=https://invalid.example", "", owner)
		if rec.Code != 200 || rec.Body.String() != owner || opener.identity != owner || opener.key != "same.png" || p.identity != owner || p.name != "same.png" || p.hash != "same-version" || p.size != 36 {
			t.Fatalf("code=%d body=%s opener=%+v provider=%+v", rec.Code, rec.Body.String(), opener, p)
		}
		if rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("Cache-Control") != "private, no-cache" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("headers=%v", rec.Header())
		}
	}
}

const samePictureTag = `".aura-previews/v1/same-version.png"`

func thumbnailWithTag(t *testing.T, s *Server, id, principal, tag string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/documents/"+id+"/thumbnail?v=same-version", nil)
	if tag != "" {
		req.Header.Set("If-None-Match", tag)
	}
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, withPrincipal(req, principal))
	return rec
}

// The browser may keep a picture and must ask before each use, so the copy it holds is shown to
// nobody the server would not show it to: after a sign-out, or to a second person on it.
func TestDocumentThumbnailIsAskedForAgainAndNotSentAgain(t *testing.T) {
	p := &apiPreviewer{}
	s := documentsServer(&previewDocumentsStore{})
	s.SetFileOpener(&fakeFileOpener{body: "png"})
	s.SetDocumentPreviewer(p)
	first := thumbnailWithTag(t, s, documentsOwner, documentsOwner, "")
	if first.Code != 200 || first.Header().Get("ETag") != samePictureTag || first.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("first=%d %v", first.Code, first.Header())
	}
	for _, tag := range []string{samePictureTag, "W/" + samePictureTag, `"other", ` + samePictureTag} {
		again := thumbnailWithTag(t, s, documentsOwner, documentsOwner, tag)
		if again.Code != 304 || again.Body.Len() != 0 || again.Header().Get("ETag") != samePictureTag || again.Header().Get("Cache-Control") != "private, no-cache" || p.calls != 1 {
			t.Fatalf("%s=%d %v after %d drawings", tag, again.Code, again.Header(), p.calls)
		}
	}
	foreign := thumbnailWithTag(t, s, documentsOwner, policyOther, samePictureTag)
	if foreign.Code != 404 || foreign.Header().Get("ETag") != "" || foreign.Header().Get("Cache-Control") != "private, no-store" || p.calls != 1 {
		t.Fatalf("another identity=%d %v", foreign.Code, foreign.Header())
	}
	if older := thumbnailWithTag(t, s, documentsOwner, documentsOwner, `".aura-previews/v0/same-version.png"`); older.Code != 200 || p.calls != 2 {
		t.Fatalf("an older picture=%d after %d drawings", older.Code, p.calls)
	}
}

// waitingPreviewer is a picture whose turn does not come.
type waitingPreviewer struct{ waiting chan struct{} }

func (p waitingPreviewer) Preview(ctx context.Context, _, _, _ string, _ documents.PreviewSource) (documents.Picture, error) {
	close(p.waiting)
	<-ctx.Done()
	return documents.Picture{}, ctx.Err()
}

// A request may wait a minute for its turn, and the daemon drains its requests for ten seconds.
func TestAThumbnailThatWaitsEndsWithTheDaemon(t *testing.T) {
	s, p := documentsServer(&previewDocumentsStore{}), waitingPreviewer{waiting: make(chan struct{})}
	s.SetFileOpener(&fakeFileOpener{})
	s.SetDocumentPreviewer(p)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/documents/"+documentsOwner+"/thumbnail", nil).WithContext(ctx)
	rec, done := httptest.NewRecorder(), make(chan struct{})
	go func() {
		defer close(done)
		s.Mux().ServeHTTP(rec, withPrincipal(req, documentsOwner))
	}()
	<-p.waiting
	s.BeginShutdown()
	<-done
	if ctx.Err() != nil || rec.Code != http.StatusRequestTimeout {
		t.Fatalf("answered %d, the request's own end %v", rec.Code, ctx.Err())
	}
}

// A picture of bytes the index has not read yet has no name, and one that failed is none.
func TestDocumentThumbnailTheHashDoesNotNameIsNeverStored(t *testing.T) {
	for name, p := range map[string]*apiPreviewer{"replaced since": {inexact: true}, "failed": {err: documents.ErrPreviewInvalid}} {
		s := documentsServer(&previewDocumentsStore{})
		s.SetFileOpener(&fakeFileOpener{body: "png"})
		s.SetDocumentPreviewer(p)
		rec := thumbnailWithTag(t, s, documentsOwner, documentsOwner, "")
		if rec.Header().Get("ETag") != "" || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s=%d %v", name, rec.Code, rec.Header())
		}
	}
	p := &apiPreviewer{inexact: true}
	s := documentsServer(&fakeDocumentsStore{})
	s.SetFileOpener(&fakeFileOpener{body: "png"})
	s.SetDocumentPreviewer(p)
	if rec := thumbnailWithTag(t, s, "d1", documentsOwner, `".aura-previews/v1/.png"`); rec.Code != 200 || p.calls != 1 || p.hash != "" {
		t.Fatalf("no hash=%d after %d drawings", rec.Code, p.calls)
	}
}
func TestDocumentThumbnailExplicitFailures(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{documents.ErrPreviewUnsupported, 415, "thumbnail_unsupported"},
		{documents.ErrPreviewTooLarge, 413, "thumbnail_too_large"},
		{documents.ErrPreviewInvalid, 422, "thumbnail_invalid"},
		{documents.ErrPreviewUnavailable, 503, "thumbnail_unavailable"},
		{errors.Join(documents.ErrPreviewUnavailable, context.Canceled), 503, "thumbnail_unavailable"},
		{context.Canceled, 408, "thumbnail_cancelled"},
		{context.DeadlineExceeded, 504, "thumbnail_timeout"},
		{errors.New("private secret"), 500, "thumbnail_failed"},
	} {
		s := documentsServer(&previewDocumentsStore{})
		s.SetFileOpener(&fakeFileOpener{})
		s.SetDocumentPreviewer(&apiPreviewer{err: c.err})
		status, body := documentsRequest(t, s, "GET", "/api/documents/"+documentsOwner+"/thumbnail", "")
		if status != c.status || body["error"] != c.code || body["message"] != nil {
			t.Fatalf("%v=%d %v", c.err, status, body)
		}
	}
	s := documentsServer(&previewDocumentsStore{})
	s.SetFileOpener(&fakeFileOpener{err: fs.ErrNotExist})
	s.SetDocumentPreviewer(&apiPreviewer{})
	if code, _ := documentsRequest(t, s, "GET", "/api/documents/"+documentsOwner+"/thumbnail", ""); code != 404 {
		t.Fatal(code)
	}
	for _, s := range []*Server{documentsServer(nil), documentsServer(&previewDocumentsStore{})} {
		if code, _ := documentsRequest(t, s, "GET", "/api/documents/"+documentsOwner+"/thumbnail", ""); code != 503 {
			t.Fatal(code)
		}
	}
}

type apiIngestionReader struct {
	identity string
	state    *arcadedb.IngestState
	err      error
}

func (f *apiIngestionReader) IngestState(_ context.Context, identity string) (*arcadedb.IngestState, error) {
	f.identity = identity
	return f.state, f.err
}
func TestDocumentIngestionPreservesNativeState(t *testing.T) {
	reader := &apiIngestionReader{}
	store := &fakeDocumentsStore{}
	s := documentsServer(store)
	s.SetDocumentIngestionReader(reader)
	for _, state := range []*arcadedb.IngestState{nil, {Status: "running", ObservedAt: "now", InProgress: 5, Finished: 20, Errors: 3}, {Status: "ready", ObservedAt: "then", Errors: 2}} {
		reader.state = state
		code, body := documentsRequest(t, s, "GET", "/api/documents/ingestion", "")
		if code != 200 || reader.identity != documentsOwner {
			t.Fatalf("status=%d identity=%s", code, reader.identity)
		}
		if body["fields_at"] != "2026-12-28T10:00:00Z" || store.identity != documentsOwner {
			t.Fatalf("fields_at = %v of %s", body["fields_at"], store.identity)
		}
		if state == nil {
			if value, ok := body["indexing"]; !ok || value != nil {
				t.Fatalf("missing=%v", body)
			}
			continue
		}
		v := body["indexing"].(map[string]any)
		if v["status"] != state.Status || v["observed_at"] != state.ObservedAt || v["errors"] != float64(state.Errors) || v["finished"] != float64(state.Finished) || v["in_progress"] != float64(state.InProgress) {
			t.Fatalf("state altered: %v", v)
		}
	}
	store.missing = []string{documentsOwner}
	if code, _ := documentsRequest(t, s, "GET", "/api/documents/ingestion", ""); code != 500 {
		t.Fatal(code)
	}
	reader.err, store.missing = errors.New("read failed"), nil
	if code, _ := documentsRequest(t, s, "GET", "/api/documents/ingestion", ""); code != 500 {
		t.Fatal(code)
	}
	if code, _ := documentsRequest(t, documentsServer(nil), "GET", "/api/documents/ingestion", ""); code != 503 {
		t.Fatal(code)
	}
}
