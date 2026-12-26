//go:build db_integration

package conversations

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/secret"
	"github.com/google/uuid"
)

func createProjectionConversation(t *testing.T, s *Store, prefix string) string {
	t.Helper()
	id := prefix + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	if _, err := s.Create(ownerCtx(), CreateParams{ID: id, IdentityID: localID, Model: "test-model"}); err != nil {
		t.Fatalf("Create conversation %s: %v", id, err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ownerCtx(), "DELETE FROM aura.conversations WHERE id = $1", id)
	})
	return id
}

func appendProjectionTurn(t *testing.T, s *Store, p AppendTurnParams) {
	t.Helper()
	if err := s.AppendTurn(ownerCtx(), p); err != nil {
		t.Fatalf("AppendTurn %s %s: %v", p.ConversationID, p.Role, err)
	}
}

func listConversationProjection(t *testing.T, s *Store, conversationID string, limit int) []ProjectionTurn {
	t.Helper()
	var out []ProjectionTurn
	after := ProjectionCursor{ConversationID: conversationID}
	for {
		turns, next, err := s.ListConversationProjectionTurns(ownerCtx(), localID, conversationID, after.Seq, limit)
		if err != nil {
			t.Fatalf("ListConversationProjectionTurns: %v", err)
		}
		if next == after {
			if len(turns) != 0 {
				t.Fatalf("a page of %d turns left the cursor at %+v", len(turns), after)
			}
			return out
		}
		out = append(out, turns...)
		after = next
	}
}

// The offer's read: one conversation's eligible turns in seq order, with sidecar content and
// the redaction the identity-wide read applies, whatever the ids of its neighbours.
func TestListConversationProjectionTurnsIsBoundedToItsConversation(t *testing.T) {
	const lateSecret = "projection-late-secret-0123456789"
	pool := migratedPool(t)
	s := New(pool, Config{RunDir: t.TempDir(), TurnCapBytes: 96})

	below := createProjectionConversation(t, s, "00000000-0000-4000-8000-")
	target := newConversation(t, s)
	above := createProjectionConversation(t, s, "ffffffff-ffff-5fff-bfff-")
	for _, neighbour := range []string{below, above} {
		appendProjectionTurn(t, s, AppendTurnParams{ConversationID: neighbour, Role: llm.RoleUser, Content: "neighbour turn"})
	}
	spilled := "a spilled question naming " + lateSecret + " " + strings.Repeat("x", 128)
	for _, p := range []AppendTurnParams{
		{Role: llm.RoleUser, Content: "first question"},
		{Role: llm.RoleAssistant, Content: "calling a tool", ToolCalls: []byte(`[{"id":"call-1","type":"function","function":{"name":"web_fetch","arguments":"{}"}}]`)},
		{Role: llm.RoleTool, Content: "tool output", ToolCallID: "call-1"},
		{Role: llm.RoleAssistant, Content: "the answer names " + lateSecret},
		{Role: llm.RoleUser, Content: spilled},
	} {
		p.ConversationID = target
		appendProjectionTurn(t, s, p)
	}
	secret.ConfigureExactRedactor([]string{"AURA_DB_TOKEN=" + lateSecret})
	t.Cleanup(func() { secret.ConfigureExactRedactor(os.Environ()) })

	turns := listConversationProjection(t, s, target, 1000)
	if got := projectionSeqs(turns); !slices.Equal(got, []int{1, 4, 5}) {
		t.Fatalf("projected seqs = %v, want the user, the answer and the spilled turn [1 4 5]", got)
	}
	for _, turn := range turns {
		if turn.ConversationID != target || turn.IdentityID != localID {
			t.Fatalf("turn from %s/%s, want %s", turn.IdentityID, turn.ConversationID, target)
		}
		if strings.Contains(turn.Content, lateSecret) || turn.ContentHash != projectionContentHash(turn.Content) {
			t.Fatalf("turn %d content %q hash %s: not redacted or not hashed", turn.Seq, turn.Content, turn.ContentHash)
		}
	}
	if want := strings.ReplaceAll(spilled, lateSecret, secret.ConfiguredValuePlaceholder); turns[2].Content != want {
		t.Fatalf("spilled turn content = %q, want the sidecar's, redacted", turns[2].Content)
	}
	if paged := listConversationProjection(t, s, target, 1); !slices.Equal(projectionSeqs(paged), []int{1, 4, 5}) {
		t.Fatalf("paged one at a time = %v, want [1 4 5] and nothing of %s", projectionSeqs(paged), above)
	}

	whole, _, err := s.ListProjectionTurns(ownerCtx(), localID, ProjectionCursor{ConversationID: "ffffffff-ffff-5fff-bfff-"}, 10)
	if err != nil {
		t.Fatalf("ListProjectionTurns: %v", err)
	}
	if !slices.ContainsFunc(whole, func(turn ProjectionTurn) bool { return turn.ConversationID == above }) {
		t.Fatal("the identity-wide read lost its other conversations")
	}
}

func TestListConversationProjectionTurnsReadsNothingItMustNotProject(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	toolOnly := newConversation(t, s)
	appendProjectionTurn(t, s, AppendTurnParams{ConversationID: toolOnly, Role: llm.RoleTool, Content: "tool output", ToolCallID: "call-1"})
	deleted := newConversation(t, s)
	appendProjectionTurn(t, s, AppendTurnParams{ConversationID: deleted, Role: llm.RoleUser, Content: "deleted question"})
	if _, err := pool.Exec(ownerCtx(), "UPDATE aura.conversations SET status = 'deleted' WHERE id = $1", deleted); err != nil {
		t.Fatalf("soft-delete: %v", err)
	}
	empty := newConversation(t, s)
	for name, id := range map[string]string{"tool-only": toolOnly, "deleted": deleted, "empty": empty} {
		if turns := listConversationProjection(t, s, id, 10); len(turns) != 0 {
			t.Errorf("%s conversation projected %d turns", name, len(turns))
		}
	}
	for _, id := range []string{"", "not-a-uuid"} {
		if _, _, err := s.ListConversationProjectionTurns(ownerCtx(), localID, id, 0, 10); err == nil {
			t.Errorf("conversation id %q read without an error, want a refusal rather than the identity's turns", id)
		}
	}
}

func projectionSeqs(turns []ProjectionTurn) []int {
	seqs := make([]int, 0, len(turns))
	for _, turn := range turns {
		seqs = append(seqs, turn.Seq)
	}
	return seqs
}

// The heads are what the reads would end on: a tool turn after the last answer, a deleted
// conversation and one with nothing to project do not move or add a head.
func TestListProjectionHeadsEndWhereTheReadsEnd(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	answered := newConversation(t, s)
	for _, p := range []AppendTurnParams{
		{Role: llm.RoleUser, Content: "first question"},
		{Role: llm.RoleAssistant, Content: "the answer"},
		{Role: llm.RoleAssistant, Content: "calling a tool", ToolCalls: []byte(`[{"id":"call-1","type":"function","function":{"name":"web_fetch","arguments":"{}"}}]`)},
		{Role: llm.RoleTool, Content: "tool output", ToolCallID: "call-1"},
		{Role: llm.RoleAssistant, Content: " \n\t "},
	} {
		p.ConversationID = answered
		appendProjectionTurn(t, s, p)
	}
	toolOnly := newConversation(t, s)
	appendProjectionTurn(t, s, AppendTurnParams{ConversationID: toolOnly, Role: llm.RoleTool, Content: "tool output", ToolCallID: "call-1"})
	deleted := newConversation(t, s)
	appendProjectionTurn(t, s, AppendTurnParams{ConversationID: deleted, Role: llm.RoleUser, Content: "deleted question"})
	if _, err := pool.Exec(ownerCtx(), "UPDATE aura.conversations SET status = 'deleted' WHERE id = $1", deleted); err != nil {
		t.Fatalf("soft-delete: %v", err)
	}
	empty := newConversation(t, s)

	heads, err := s.ListProjectionHeads(ownerCtx(), localID)
	if err != nil {
		t.Fatalf("ListProjectionHeads: %v", err)
	}
	if heads[answered] != 2 {
		t.Fatalf("head of the answered conversation = %d, want 2, the last turn its read returns", heads[answered])
	}
	if last := listConversationProjection(t, s, answered, 10); last[len(last)-1].Seq != heads[answered] {
		t.Fatalf("the read ends on seq %d, the head says %d", last[len(last)-1].Seq, heads[answered])
	}
	for name, id := range map[string]string{"tool-only": toolOnly, "deleted": deleted, "empty": empty} {
		if head, ok := heads[id]; ok {
			t.Errorf("%s conversation has head %d, want none", name, head)
		}
	}
	if _, err := s.ListProjectionHeads(ownerCtx(), "not-a-uuid"); err == nil {
		t.Error("an identity that is not a uuid was read without an error")
	}
}
