//go:build db_integration

package agui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/google/uuid"
)

// The list makes the main chat and puts it first, and every route that would change it answers
// 409 main_chat.
func TestConversationsAPI_MainChat(t *testing.T) {
	pool := migratedPool(t)
	store := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	other := seedConversation(t, store, pool, []conversations.AppendTurnParams{
		{Seq: 1, Role: llm.RoleUser, Content: "x"},
	})
	run := &scriptedRunner{conv: store}
	server := NewServer(run, store, ServerConfig{})
	server.SetAssetService(&fakeAssetService{})
	server.SetOwnerExportDestination(NewMemoryExportDestination(1 << 20))
	mux := server.Mux()
	// The export routes take a principal, which RequireAuth plants in the running server.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, withPrincipal(r, localIdentityID))
	}))
	t.Cleanup(srv.Close)

	code, body := getJSON(t, srv, "/api/conversations")
	if code != http.StatusOK {
		t.Fatalf("list = %d: %s", code, body)
	}
	var rows []conversations.Conversation
	if err := json.Unmarshal([]byte(body), &rows); err != nil {
		t.Fatalf("decode list: %v (%s)", err, body)
	}
	if len(rows) < 2 || rows[0].Kind != conversations.KindMain || rows[0].Title != "Aura" {
		t.Fatalf("list = %+v, want the main chat first", rows)
	}
	for _, row := range rows[1:] {
		if row.Kind != conversations.KindChat {
			t.Errorf("row %s has kind %q", row.ID, row.Kind)
		}
	}
	if !strings.Contains(body, other) {
		t.Errorf("the other chat %s is missing: %s", other, body)
	}
	mainID := rows[0].ID

	changes := []struct{ method, path, body string }{
		{http.MethodPost, "/rename", `{"title":"x"}`},
		{http.MethodPost, "/archive", ""},
		{http.MethodDelete, "", ""},
		{http.MethodPost, "/export-delete", ""},
		{http.MethodPost, "/edit", `{"diverge_seq":1,"content":"x"}`},
	}
	for _, c := range changes {
		code, body := doReq(t, srv, c.method, "/api/conversations/"+mainID+c.path, c.body)
		if code != http.StatusConflict || strings.TrimSpace(body) != `{"error":"main_chat"}` {
			t.Errorf("%s %q = %d %s, want 409 main_chat", c.method, c.path, code, body)
		}
	}
	for _, c := range changes {
		code, body := doReq(t, srv, c.method, "/api/conversations/"+uuid.NewString()+c.path, c.body)
		if code != http.StatusNotFound {
			t.Errorf("%s %q on an id of nobody's = %d %s, want 404", c.method, c.path, code, body)
		}
	}
	if code, body := getJSON(t, srv, "/api/conversations/"+mainID+"/owner-export"); code != http.StatusOK {
		t.Errorf("exporting the main chat = %d: %s", code, body)
	}
}

// A chat where Aura wrote is unread until the person has had its last turn on screen. The main chat
// is looked at like any other.
func TestConversationsAPI_Seen(t *testing.T) {
	pool := migratedPool(t)
	store := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	id := seedConversation(t, store, pool, []conversations.AppendTurnParams{
		{Seq: 1, Role: llm.RoleUser, Content: "x"}, {Seq: 2, Role: llm.RoleAssistant, Content: "y"},
	})
	mux := NewServer(&scriptedRunner{conv: store}, store, ServerConfig{}).Mux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	list := func() (main string, unread bool) {
		t.Helper()
		code, body := getJSON(t, srv, "/api/conversations")
		var rows []conversations.Conversation
		if err := json.Unmarshal([]byte(body), &rows); err != nil || code != http.StatusOK || len(rows) == 0 {
			t.Fatalf("list = %d, %v: %s", code, err, body)
		}
		for _, row := range rows {
			if row.ID == id {
				unread = row.Unread
			}
		}
		return rows[0].ID, unread
	}
	main, unread := list()
	if !unread {
		t.Error("an answer nobody looked at is not unread")
	}
	for _, step := range []struct {
		id     string
		seq    string
		unread bool
	}{{id, "1", true}, {id, "2", false}, {id, "1", false}, {main, "1", false}} {
		if code, body := doReq(t, srv, http.MethodPost, "/api/conversations/"+step.id+"/seen", `{"seq":`+step.seq+`}`); code != http.StatusNoContent {
			t.Errorf("seeing %s up to %s = %d %s, want 204", step.id, step.seq, code, body)
		}
		if _, unread := list(); unread != step.unread {
			t.Errorf("after %s the chat is unread: %v", step.seq, unread)
		}
	}
	if code, body := doReq(t, srv, http.MethodPost, "/api/conversations/"+uuid.NewString()+"/seen", `{"seq":1}`); code != http.StatusNotFound {
		t.Errorf("seeing nobody's chat = %d %s, want 404", code, body)
	}
}
