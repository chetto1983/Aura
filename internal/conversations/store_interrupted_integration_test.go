//go:build db_integration

package conversations

import (
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

// The assistant turn the runner writes for a round with no answer persists its reason code
// (migration 0164) beside the English content the model reads; an ordinary answer persists none,
// and the display read returns the marked turns alone, with their codes.
func TestListInterruptedTurnsReturnsTheCodeOfEachMarkedTurn(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	convID := newConversation(t, s)
	ctx := ownerCtx()
	for _, p := range []AppendTurnParams{
		{Seq: 1, Role: llm.RoleSystem, Content: "you are aura"},
		{Seq: 2, Role: llm.RoleUser, Content: "summarise the report"},
		{Seq: 3, Role: llm.RoleAssistant, Content: "[run interrupted before it produced an answer: the model did not answer in time; the question above is unanswered — send it again to retry]", Interrupted: InterruptedTimeout},
		{Seq: 4, Role: llm.RoleUser, Content: "summarise the report"},
		{Seq: 5, Role: llm.RoleAssistant, Content: "Here is the summary."},
		{Seq: 6, Role: llm.RoleUser, Content: "and the appendix?"},
		{Seq: 7, Role: llm.RoleAssistant, Content: "[run interrupted before it produced an answer: the run was stopped; the question above is unanswered — send it again to retry]", Interrupted: InterruptedStopped},
	} {
		p.ConversationID = convID
		if err := s.AppendTurn(ctx, p); err != nil {
			t.Fatalf("AppendTurn seq %d: %v", p.Seq, err)
		}
	}

	got, err := s.ListInterruptedTurns(ctx, convID, SeqSpan{})
	if err != nil {
		t.Fatalf("ListInterruptedTurns: %v", err)
	}
	if want := []InterruptedTurn{{Seq: 3, Reason: InterruptedTimeout}, {Seq: 7, Reason: InterruptedStopped}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ListInterruptedTurns = %+v, want %+v", got, want)
	}
	if err := s.AppendTurn(ctx, AppendTurnParams{ConversationID: convID, Seq: 8, Role: llm.RoleAssistant,
		Content: "x", Interrupted: InterruptedReason("the run was stopped")}); err == nil {
		t.Fatal("AppendTurn stored a phrase as the reason; only a bounded code is accepted")
	}
	if _, err := s.ListInterruptedTurns(ctx, "not-a-uuid", SeqSpan{}); err == nil {
		t.Fatal("ListInterruptedTurns accepted a malformed conversation id")
	}
}

// A share reads the branch with each interrupted round's code keyed by its message's index, so the
// code lands on the message it was written for even though the history carries no seq. Only an
// assistant message takes a code: one the store holds on a user turn marks nothing.
func TestLoadBranchHistoryKeysEachCodeByItsMessage(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	convID := newConversation(t, s)
	ctx := ownerCtx()
	for _, p := range []AppendTurnParams{
		{Seq: 1, Role: llm.RoleSystem, Content: "you are aura"},
		{Seq: 2, Role: llm.RoleUser, Content: "summarise the report", Interrupted: InterruptedStopped},
		{Seq: 3, Role: llm.RoleAssistant, Content: "[run interrupted]", Interrupted: InterruptedTimeout},
		{Seq: 4, Role: llm.RoleUser, Content: "summarise the report"},
		{Seq: 5, Role: llm.RoleAssistant, Content: "Here is the summary."},
	} {
		p.ConversationID = convID
		if err := s.AppendTurn(ctx, p); err != nil {
			t.Fatalf("AppendTurn seq %d: %v", p.Seq, err)
		}
	}

	msgs, reasons, err := s.LoadBranchHistory(ctx, convID, 0)
	if err != nil {
		t.Fatalf("LoadBranchHistory: %v", err)
	}
	if len(msgs) != 5 || msgs[2].Content != "[run interrupted]" {
		t.Fatalf("messages = %+v, want the five turns in order", msgs)
	}
	if want := map[int]string{2: "timeout"}; !reflect.DeepEqual(reasons, want) {
		t.Fatalf("reasons = %v, want %v", reasons, want)
	}
	if _, _, err := s.LoadBranchHistory(ctx, "not-a-uuid", 0); err == nil {
		t.Fatal("LoadBranchHistory accepted a malformed conversation id")
	}
}

// Shape B of the 2026-11-30 review on the real store: a delivery and then an interrupted round's
// notice land while a call still waits, and the reorder draws the result first. The code follows
// the notice to its new place and never lands on the delivery now drawn at the notice's old one.
func TestLoadBranchHistoryFollowsANoticeTheReorderMoved(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	convID := newConversation(t, s)
	ctx := ownerCtx()
	for _, turn := range reviewReorderShapeB() {
		p := AppendTurnParams{ConversationID: convID, Seq: turn.Seq, Role: turn.Role, Content: turn.Content,
			ToolCallID: turn.ToolCallID, ToolCalls: turn.ToolCalls}
		if turn.Seq == 4 {
			p.Interrupted = InterruptedUnavailable
		}
		if err := s.AppendTurn(ctx, p); err != nil {
			t.Fatalf("AppendTurn seq %d: %v", turn.Seq, err)
		}
	}

	msgs, reasons, err := s.LoadBranchHistory(ctx, convID, 0)
	if err != nil {
		t.Fatalf("LoadBranchHistory: %v", err)
	}
	if len(msgs) != 5 || msgs[4].Content != "NOTICE run interrupted" || msgs[3].Role != llm.RoleAssistant {
		t.Fatalf("messages = %+v, want the result drawn before the delivery and the notice", msgs)
	}
	if want := map[int]string{4: "unavailable"}; !reflect.DeepEqual(reasons, want) {
		t.Fatalf("reasons = %v, want %v: the notice's code, not on the delivery", reasons, want)
	}
}
