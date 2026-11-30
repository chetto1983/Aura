//go:build db_integration

package agui

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
)

// Shape B of the 2026-11-30 review, from the real store to the cockpit snapshot: a delivery and
// then an interrupted round's notice land while a call still waits for its result. The store's
// own repair draws the result first and moves both records one place later; the code follows
// the notice to its new place, and the delivery drawn at the notice's old place keeps its text.
func TestSnapshotFromTheStoreFollowsANoticeTheReorderMoved(t *testing.T) {
	pool := migratedPool(t)
	store := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	calls := []byte(`[{"id":"c1","type":"function","function":{"name":"web_search","arguments":"{}"}}]`)
	tid := seedConversation(t, store, pool, []conversations.AppendTurnParams{
		{Seq: 1, Role: llm.RoleUser, Content: "cerca il meteo"},
		{Seq: 2, Role: llm.RoleAssistant, ToolCalls: calls},
		{Seq: 3, Role: llm.RoleAssistant, Content: "DELIVERY Buongiorno, ecco il promemoria delle 9."},
		{Seq: 4, Role: llm.RoleAssistant, Content: interruptedNotice, Interrupted: conversations.InterruptedUnavailable},
		{Seq: 5, Role: llm.RoleTool, ToolCallID: "c1", Content: "sunny"},
	})
	// RequireAuth puts the owner on every request in production.
	req := httptest.NewRequest(http.MethodGet, "/threads/"+tid+"/messages", nil)
	messages := snapshotWireFor(t, NewServer(nil, store, ServerConfig{}), req.WithContext(identityctx.WithIdentityID(req.Context(), localIdentityID)))

	if result := messageByID(t, messages, "msg-3"); result.ToolCallID != "c1" {
		t.Fatalf("place 3 = %+v, want the waiting call's result drawn first", result)
	}
	if delivery := messageByID(t, messages, "msg-4"); delivery.Interrupted != "" || delivery.Content != "DELIVERY Buongiorno, ecco il promemoria delle 9." {
		t.Fatalf("the delivery at the notice's old place = %+v, want its text and no code", delivery)
	}
	if notice := messageByID(t, messages, "msg-5"); notice.Interrupted != "unavailable" || notice.Content != interruptedNotice {
		t.Fatalf("the moved notice = %+v, want the code of its own turn", notice)
	}
}
