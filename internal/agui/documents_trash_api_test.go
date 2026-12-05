package agui

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/docfields"
)

func (f *fakeDocumentsStore) TrashList(_ context.Context, id string) ([]docfields.TrashedDocument, error) {
	return []docfields.TrashedDocument{{RecordID: "r1", FileName: "a.pdf", OriginalKey: "docs/a.pdf", TrashKey: ".aura-trash/r1/docs/a.pdf"}},
		f.note(id, "trash list")
}

// fakeTrash records what the routes asked of the trash, under which identity. A record in
// missing is not in that identity's trash, and one in taken has its old name held by another file.
type fakeTrash struct {
	identity string
	calls    []string
	missing  []string
	taken    []string
	held     []string
}

func (f *fakeTrash) TrashKey(_ context.Context, id, key string) (docfields.TrashedDocument, error) {
	f.identity, f.calls = id, append(f.calls, "trash "+key)
	return docfields.TrashedDocument{RecordID: "r1", OriginalKey: key, TrashKey: ".aura-trash/r1/" + key,
		PurgeAfter: time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)}, nil
}

func (f *fakeTrash) Restore(_ context.Context, id, recordID string) (string, error) {
	f.identity, f.calls = id, append(f.calls, "restore "+recordID)
	switch {
	case slices.Contains(f.missing, recordID):
		return "", fmt.Errorf("%w: %s", docfields.ErrNotFound, recordID)
	case slices.Contains(f.taken, recordID):
		return "", fmt.Errorf("%w: docs/a.pdf", assets.ErrRestoreTaken)
	case slices.Contains(f.held, recordID):
		return "", fmt.Errorf("%w: docs/a.pdf", assets.ErrDestinationHeld)
	}
	return "docs/a.pdf", nil
}

func (f *fakeTrash) Purge(_ context.Context, id, recordID string) error {
	f.identity, f.calls = id, append(f.calls, "purge "+recordID)
	if slices.Contains(f.missing, recordID) {
		return fmt.Errorf("%w: %s", docfields.ErrNotFound, recordID)
	}
	return nil
}

func trashServer(store *fakeDocumentsStore, trash *fakeTrash) *Server {
	s := documentsServer(store)
	s.SetDocumentsTrash(trash)
	return s
}

func TestDocumentTrashRoutesWorkForThePrincipal(t *testing.T) {
	store, trash := &fakeDocumentsStore{}, &fakeTrash{}
	s := trashServer(store, trash)
	code, body := documentsRequest(t, s, http.MethodPost, "/api/documents/d1/trash", "")
	trashed, _ := body["trashed"].(map[string]any)
	if code != http.StatusOK || trashed["record_id"] != "r1" || trashed["purge_after"] != "2027-01-04T00:00:00Z" {
		t.Fatalf("trash = %d %v", code, body)
	}
	if _, leaks := trashed["TrashKey"]; leaks {
		t.Fatalf("the trash key is the server's, not the page's: %v", trashed)
	}
	code, body = documentsRequest(t, s, http.MethodGet, "/api/documents/trash", "")
	if docs, _ := body["documents"].([]any); code != http.StatusOK || len(docs) != 1 {
		t.Fatalf("list = %d %v", code, body)
	}
	if code, body := documentsRequest(t, s, http.MethodPost, "/api/documents/trash/r1/restore", ""); code != http.StatusOK || body["source_key"] != "docs/a.pdf" {
		t.Fatalf("restore = %d %v", code, body)
	}
	if code, _ := documentsRequest(t, s, http.MethodDelete, "/api/documents/trash/r1", ""); code != http.StatusOK {
		t.Fatalf("purge = %d", code)
	}
	if store.identity != documentsOwner || trash.identity != documentsOwner {
		t.Fatalf("identities %s and %s, want the principal", store.identity, trash.identity)
	}
	want := []string{"trash docs/d1.pdf", "restore r1", "purge r1"}
	if strings.Join(trash.calls, "|") != strings.Join(want, "|") {
		t.Fatalf("trash calls %v, want %v", trash.calls, want)
	}
}

func TestDocumentTrashRoutesRefuseWhatIsNotThePrincipals(t *testing.T) {
	trash := &fakeTrash{missing: []string{"theirs"}, taken: []string{"r2"}, held: []string{"r3"}}
	s := trashServer(&fakeDocumentsStore{missing: []string{"theirs"}}, trash)
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/api/documents/theirs/trash"},
		{http.MethodPost, "/api/documents/trash/theirs/restore"},
		{http.MethodDelete, "/api/documents/trash/theirs"},
	} {
		if code, body := documentsRequest(t, s, c.method, c.path, ""); code != http.StatusNotFound || body["error"] != "not_found" {
			t.Errorf("%s %s = %d %v, want 404", c.method, c.path, code, body)
		}
	}
	if slices.Contains(trash.calls, "trash docs/theirs.pdf") {
		t.Fatalf("another identity's document reached the trash: %v", trash.calls)
	}
	if code, body := documentsRequest(t, s, http.MethodPost, "/api/documents/trash/r2/restore", ""); code != http.StatusConflict || body["error"] != "conflict" {
		t.Fatalf("restore over a taken name = %d %v, want 409", code, body)
	}
	if code, body := documentsRequest(t, s, http.MethodPost, "/api/documents/trash/r3/restore", ""); code != http.StatusConflict || body["error"] != "conflict" {
		t.Fatalf("restore onto a name an asset holds = %d %v, want 409", code, body)
	}
}

func TestDocumentTrashRoutesAnswer503WithoutATrash(t *testing.T) {
	s := documentsServer(&fakeDocumentsStore{})
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/api/documents/d1/trash"},
		{http.MethodPost, "/api/documents/trash/r1/restore"},
		{http.MethodDelete, "/api/documents/trash/r1"},
	} {
		if code, body := documentsRequest(t, s, c.method, c.path, ""); code != http.StatusServiceUnavailable || body["error"] != "trash_unavailable" {
			t.Errorf("%s %s = %d %v, want 503 trash_unavailable", c.method, c.path, code, body)
		}
	}
}
