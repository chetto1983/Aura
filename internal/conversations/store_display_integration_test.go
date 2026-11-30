//go:build db_integration

// Integration tests for the reads a reader of the conversation gets (spec 2026-10-27, D5 and
// D12): the snapshot's tree and the share's single path. Run via:
//
//	go test -tags db_integration -race ./internal/conversations -run 'TestDisplayTurns|TestLatestBranch' -count=1
package conversations

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

func TestDisplayTurns_EveryBranchWithTheTurnItContinues(t *testing.T) {
	s := newStore(t, migratedPool(t))
	convID := seedThree(t, s)
	forked, err := s.ForkBranch(ownerCtx(), convID, 3, llm.RoleUser, "U2 edited")
	if err != nil {
		t.Fatalf("ForkBranch: %v", err)
	}
	answer := appendAt(t, s, convID, llm.RoleAssistant, "A2 to the edit", nil)

	turns, err := s.LoadDisplayTurns(ownerCtx(), convID)
	if err != nil {
		t.Fatalf("LoadDisplayTurns: %v", err)
	}
	want := []struct {
		seq, parent int
		content     string
	}{{1, 0, "U1"}, {2, 1, "A1"}, {3, 2, "U2"}, {forked, 2, "U2 edited"}, {answer, forked, "A2 to the edit"}}
	if len(turns) != len(want) {
		t.Fatalf("display turns = %+v, want %d", turns, len(want))
	}
	for i, w := range want {
		got := turns[i]
		if got.Seq != w.seq || got.ParentSeq != w.parent || got.Message.Content != w.content {
			t.Errorf("turn %d = seq %d parent %d %q, want seq %d parent %d %q",
				i, got.Seq, got.ParentSeq, got.Message.Content, w.seq, w.parent, w.content)
		}
	}
}

// TestDisplayTurns_AnOrphanResultsChildContinuesItsParent: a tool result with no call is not
// drawn, as the model never sees it, and the turn written after it hangs from the turn before.
func TestDisplayTurns_AnOrphanResultsChildContinuesItsParent(t *testing.T) {
	s := newStore(t, migratedPool(t))
	convID := newConversation(t, s)
	appendAt(t, s, convID, llm.RoleUser, "U1", nil)
	if _, err := s.AppendTurnSeq(ownerCtx(), AppendTurnParams{
		ConversationID: convID, Role: llm.RoleTool, ToolCallID: "stray", Content: "orphan",
	}); err != nil {
		t.Fatalf("append orphan: %v", err)
	}
	reply := appendAt(t, s, convID, llm.RoleAssistant, "A1", nil)

	turns, err := s.LoadDisplayTurns(ownerCtx(), convID)
	if err != nil {
		t.Fatalf("LoadDisplayTurns: %v", err)
	}
	if len(turns) != 2 || turns[1].Seq != reply || turns[1].ParentSeq != 1 {
		t.Fatalf("display turns = %+v, want U1 then A1 hanging from seq 1", turns)
	}
}

func TestLatestBranch_ANonPositiveLeafIsTheBranchWrittenLast(t *testing.T) {
	s := newStore(t, migratedPool(t))
	convID := seedThree(t, s)
	if _, err := s.ForkBranch(ownerCtx(), convID, 1, llm.RoleUser, "U1 rewritten"); err != nil {
		t.Fatalf("ForkBranch: %v", err)
	}

	hist, _, err := s.LoadBranchHistory(ownerCtx(), convID, 0)
	if err != nil {
		t.Fatalf("LoadBranchHistory: %v", err)
	}
	if len(hist) != 1 || hist[0].Content != "U1 rewritten" {
		t.Fatalf("latest branch = %+v, want only the rewritten root", hist)
	}
}

// TestManagedAndDisplayLoadersAgree: the model's context and the display draw the same pairs
// from the same stored turns when no call is open. Both loaders run on one fixture: a call with
// no result, a result with no call, and a record turn between a call and its result.
func TestManagedAndDisplayLoadersAgree(t *testing.T) {
	s := newStore(t, migratedPool(t))
	convID := newConversation(t, s)
	calls := func(c ...llm.ToolCall) []byte {
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for _, p := range []AppendTurnParams{
		{Role: llm.RoleUser, Content: "U1"},
		{Role: llm.RoleAssistant, ToolCalls: calls(openCall("c1", "web_search"), openCall("c2", "web_fetch"))},
		{Role: llm.RoleTool, ToolCallID: "c2", Content: "fetched"},
		{Role: llm.RoleTool, ToolCallID: "stray", Content: "orphan"},
		{Role: llm.RoleUser, Content: "U2"},
		{Role: llm.RoleAssistant, ToolCalls: calls(openCall("c3", "run_python"))},
		{Role: llm.RoleAssistant, Content: "scheduled run record"},
		{Role: llm.RoleTool, ToolCallID: "c3", Content: "ran"},
	} {
		p.ConversationID = convID
		if _, err := s.AppendTurnSeq(ownerCtx(), p); err != nil {
			t.Fatalf("append %+v: %v", p, err)
		}
	}
	managed, err := s.LoadManagedHistory(ownerCtx(), convID, 0, ContextConfig{ContextWindow: 128_000})
	if err != nil {
		t.Fatalf("LoadManagedHistory: %v", err)
	}
	display, err := s.LoadDisplayTurns(ownerCtx(), convID)
	if err != nil {
		t.Fatalf("LoadDisplayTurns: %v", err)
	}
	shown := DisplayMessages(display)
	if !reflect.DeepEqual(shown, managed) {
		t.Fatalf("display and model context differ:\ndisplay %+v\n  model %+v", shown, managed)
	}
	if stand := toolMessagesFor(managed, "c1"); len(stand) != 1 || len(toolMessagesFor(managed, "stray")) != 0 {
		t.Fatalf("model context %+v, want c1's stand-in and no stray result", managed)
	}
}
