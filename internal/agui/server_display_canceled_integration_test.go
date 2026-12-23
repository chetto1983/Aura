//go:build db_integration

package agui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolinvocations"
	"github.com/google/uuid"
)

// A stopped command, from its end row in the real ledger to the snapshot a reload reads: it may
// have acted, so its outcome is unknown and it never reads as done.
func TestSnapshotFromTheLedgerTellsAStoppedCall(t *testing.T) {
	pool := migratedPool(t)
	store := conversations.New(pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	call := []byte(`[{"id":"c1","type":"function","function":{"name":"shell_exec","arguments":"{}"}}]`)
	tid := seedConversation(t, store, pool, []conversations.AppendTurnParams{
		{Seq: 1, Role: llm.RoleUser, Content: "sleep"},
		{Seq: 2, Role: llm.RoleAssistant, ToolCalls: call},
		{Seq: 3, Role: llm.RoleTool, ToolCallID: "c1", Content: "[command cancelled]"},
	})
	ledger := toolinvocations.New(pool)
	now := time.Now().UTC()
	row := toolinvocations.Event{ConversationID: tid, RequestID: uuid.NewString(), ToolCallID: "c1",
		ToolName: "shell_exec", Event: toolinvocations.EventStart, StartedAt: now}
	if err := ledger.Insert(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	row.Event, row.EndedAt, row.Status = toolinvocations.EventEnd, now, toolinvocations.StatusCanceled
	if err := ledger.Insert(context.Background(), row); err != nil {
		t.Fatalf("the stopped call's end row: %v", err)
	}

	server := NewServer(nil, store, ServerConfig{})
	server.SetToolInvocationReader(ledger)
	req := httptest.NewRequest(http.MethodGet, "/threads/"+tid+"/messages", nil)
	messages := snapshotWireFor(t, server, req.WithContext(identityctx.WithIdentityID(req.Context(), localIdentityID)))
	if result := messageByID(t, messages, "msg-3"); !result.OutcomeUnknown || !result.IsError {
		t.Fatalf("the stopped call = %+v, want an unknown outcome", result)
	}
}
