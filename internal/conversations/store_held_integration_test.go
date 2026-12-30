//go:build db_integration

package conversations

import (
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

// The tool turn of a call held behind a parked one persists held = true (migration 0163) and an
// ordinary result persists false; the display read returns the held seqs alone.
func TestListHeldToolTurnsReturnsOnlyTheHeldOnes(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	convID := newConversation(t, s)
	ctx := ownerCtx()
	for _, p := range []AppendTurnParams{
		{Seq: 1, Role: llm.RoleSystem, Content: "you are aura"},
		{Seq: 2, Role: llm.RoleUser, Content: "tidy up"},
		{Seq: 3, Role: llm.RoleAssistant, ToolCalls: []byte(`[{"id":"A","type":"function","function":{"name":"read_notes","arguments":"{}"}},{"id":"W","type":"function","function":{"name":"notes_write","arguments":"{}"}}]`)},
		{Seq: 4, Role: llm.RoleTool, ToolCallID: "A", Content: "ran"},
		{Seq: 5, Role: llm.RoleTool, ToolCallID: "W", Content: "Not run", Held: true},
	} {
		p.ConversationID = convID
		if err := s.AppendTurn(ctx, p); err != nil {
			t.Fatalf("AppendTurn seq %d: %v", p.Seq, err)
		}
	}

	got, err := s.ListHeldToolTurns(ctx, convID, SeqSpan{})
	if err != nil {
		t.Fatalf("ListHeldToolTurns: %v", err)
	}
	if want := []int{5}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ListHeldToolTurns = %v, want %v", got, want)
	}
	if _, err := s.ListHeldToolTurns(ctx, "not-a-uuid", SeqSpan{}); err == nil {
		t.Fatal("ListHeldToolTurns accepted a malformed conversation id")
	}
}
