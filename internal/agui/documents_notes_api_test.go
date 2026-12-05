package agui

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
)

func (f *fakeDocumentsStore) Notes(_ context.Context, id, documentID string) ([]docfields.Note, error) {
	return []docfields.Note{{ID: "n1", Text: "<b>x</b>", Author: docfields.SetByOperator, At: time.Unix(0, 0).UTC()}},
		f.note(id, "notes", documentID)
}

// AddNote refuses blank text as docfields.Store.AddNote does, so the route's status is the one a
// refused note gets.
func (f *fakeDocumentsStore) AddNote(_ context.Context, id, documentID, text string) (docfields.Note, error) {
	if strings.TrimSpace(text) == "" {
		return docfields.Note{}, fmt.Errorf("%w: a note needs text", docfields.ErrInvalid)
	}
	return docfields.Note{ID: "n2", Text: text, Author: docfields.SetByOperator}, f.note(id, "add note "+text, documentID)
}

func (f *fakeDocumentsStore) DeleteNote(_ context.Context, id, documentID, noteID string) error {
	return f.note(id, "delete note "+noteID, documentID, noteID)
}

func TestDocumentNotesAddListAndDeleteForThePrincipal(t *testing.T) {
	store := &fakeDocumentsStore{}
	s := documentsServer(store)
	code, body := documentsRequest(t, s, http.MethodPost, "/api/documents/d1/notes", `{"text":"richiamare il fornitore"}`)
	if note, _ := body["note"].(map[string]any); code != http.StatusCreated || note["text"] != "richiamare il fornitore" {
		t.Fatalf("add = %d %v", code, body)
	}
	code, body = documentsRequest(t, s, http.MethodGet, "/api/documents/d1/notes", "")
	if notes, _ := body["notes"].([]any); code != http.StatusOK || len(notes) != 1 {
		t.Fatalf("list = %d %v", code, body)
	}
	if code, _ := documentsRequest(t, s, http.MethodDelete, "/api/documents/d1/notes/n1", ""); code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}
	want := []string{"add note richiamare il fornitore", "notes", "delete note n1"}
	if store.identity != documentsOwner || strings.Join(store.calls, "|") != strings.Join(want, "|") {
		t.Fatalf("identity %s, calls %v", store.identity, store.calls)
	}
}

func TestDocumentNotesRefuseABlankNoteAndAnotherIdentitysDocument(t *testing.T) {
	store := &fakeDocumentsStore{missing: []string{"theirs", "gone"}}
	s := documentsServer(store)
	for _, body := range []string{`{"text":"   "}`, `{}`, `{"text":"x","extra":1}`} {
		if code, _ := documentsRequest(t, s, http.MethodPost, "/api/documents/d1/notes", body); code != http.StatusBadRequest {
			t.Errorf("note %s = %d, want 400", body, code)
		}
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/documents/theirs/notes", ""},
		{http.MethodPost, "/api/documents/theirs/notes", `{"text":"x"}`},
		{http.MethodDelete, "/api/documents/theirs/notes/n1", ""},
		{http.MethodDelete, "/api/documents/d1/notes/gone", ""},
	} {
		if code, body := documentsRequest(t, s, c.method, c.path, c.body); code != http.StatusNotFound || body["error"] != "not_found" {
			t.Errorf("%s %s = %d %v, want 404", c.method, c.path, code, body)
		}
	}
}
