//go:build db_integration

package conversations

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
)

// A record is found by its key alone, a spilled one whole, and only by the person whose chat it is in.
func TestRecordIsReadByItsKey(t *testing.T) {
	s := New(migratedPool(t), Config{RunDir: t.TempDir(), TurnCapBytes: 64})
	convID, long := newConversation(t, s), strings.Repeat("è lunga ", 40)
	for key, text := range map[string]string{"run:1": "corta", "run:2": long, "": "una risposta"} {
		if err := s.AppendTurn(ownerCtx(), AppendTurnParams{ConversationID: convID, Role: llm.RoleAssistant, Content: text, DeliveryKey: key}); err != nil {
			t.Fatal(err)
		}
	}
	for key, want := range map[string]string{"run:1": "corta", "run:2": long, "run:3": "", "": ""} {
		if got, err := s.Record(ownerCtx(), convID, key); err != nil || got != want {
			t.Errorf("%q reads %q, %v; want %q", key, got, err, want)
		}
	}
	stranger := identityctx.WithIdentityID(t.Context(), uuid.NewString())
	if got, err := s.Record(stranger, convID, "run:1"); err != nil || got != "" {
		t.Errorf("a stranger reads %q, %v", got, err)
	}
	if _, err := s.Record(ownerCtx(), "main", "run:1"); err == nil {
		t.Error("a conversation that is no id reads")
	}
}
