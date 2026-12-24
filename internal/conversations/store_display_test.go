package conversations

import (
	"reflect"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

func displayTurn(seq, parent int, m llm.Message) DisplayTurn {
	return DisplayTurn{Seq: seq, ParentSeq: parent, Message: m}
}

// TestRepairDisplayTurns_KeepsEachTurnsPlace pins the rule the history snapshot relies on
// (spec 2026-10-27, §4.3): the repair the model context gets keeps the seq of every turn it
// keeps, a result it synthesizes hangs from the assistant whose call it answers, and a turn
// whose parent it dropped hangs from that parent's parent.
func TestRepairDisplayTurns_KeepsEachTurnsPlace(t *testing.T) {
	t.Parallel()
	calls := []llm.ToolCall{{ID: "c1", Type: "function"}, {ID: "c2", Type: "function"}}
	calls[0].Function.Name = "web_search"
	calls[1].Function.Name = "web_fetch"
	in := []DisplayTurn{
		displayTurn(1, 0, llm.Message{Role: llm.RoleUser, Content: "U1"}),
		displayTurn(2, 1, llm.Message{Role: llm.RoleAssistant, ToolCalls: calls}),
		displayTurn(3, 2, llm.Message{Role: llm.RoleTool, ToolCallID: "c2", Content: "fetched"}),
		displayTurn(4, 3, llm.Message{Role: llm.RoleTool, ToolCallID: "stray", Content: "orphan"}),
		displayTurn(5, 4, llm.Message{Role: llm.RoleUser, Content: "U2"}),
		displayTurn(6, 0, llm.Message{Role: llm.RoleUser, Content: "U1 rewritten"}),
	}

	got := repairDisplayTurns(in)

	want := []DisplayTurn{
		in[0],
		in[1],
		displayTurn(0, 2, llm.Message{Role: llm.RoleTool, ToolCallID: "c1", Content: RecoveryToolResultContent(calls[0])}),
		in[2],
		displayTurn(5, 3, in[4].Message),
		in[5],
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repaired turns:\n got %+v\nwant %+v", got, want)
	}
}

// TestRepairDisplayTurns_ADroppedChainClimbsToTheTurnKept: two orphans in a row both go, and
// the turn after them continues the turn before them.
func TestRepairDisplayTurns_ADroppedChainClimbsToTheTurnKept(t *testing.T) {
	t.Parallel()
	in := []DisplayTurn{
		displayTurn(1, 0, llm.Message{Role: llm.RoleUser, Content: "U1"}),
		displayTurn(2, 1, llm.Message{Role: llm.RoleTool, ToolCallID: "a", Content: "orphan"}),
		displayTurn(3, 2, llm.Message{Role: llm.RoleTool, ToolCallID: "b", Content: "orphan"}),
		displayTurn(4, 3, llm.Message{Role: llm.RoleAssistant, Content: "A1"}),
	}

	got := repairDisplayTurns(in)

	want := []DisplayTurn{in[0], displayTurn(4, 1, in[3].Message)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("repaired turns:\n got %+v\nwant %+v", got, want)
	}
}

// TestRepairDisplayTurns_TheMessagesAreTheModelsRepair: the display and the model context
// run the same repair, so stripping the tree gives back LoadHistory's messages.
func TestRepairDisplayTurns_TheMessagesAreTheModelsRepair(t *testing.T) {
	t.Parallel()
	call := llm.ToolCall{ID: "c1", Type: "function"}
	call.Function.Name = "run_python"
	msgs := []llm.Message{
		{Role: llm.RoleUser, Content: "U1"},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}},
		{Role: llm.RoleUser, Content: "U2"},
		{Role: llm.RoleTool, ToolCallID: "late", Content: "orphan"},
	}
	in := make([]DisplayTurn, len(msgs))
	for i, m := range msgs {
		in[i] = displayTurn(i+1, i, m)
	}

	model, shown := repairManagedToolMessagePairs(msgs), DisplayMessages(repairDisplayTurns(in))
	if !reflect.DeepEqual(shown, model) {
		t.Fatalf("display messages differ from the model's repair:\ndisplay %+v\n  model %+v", shown, model)
	}
}

func TestRepairDisplayTurns_Empty(t *testing.T) {
	t.Parallel()
	if got := repairDisplayTurns(nil); len(got) != 0 {
		t.Fatalf("repair(nil) = %+v, want none", got)
	}
}

// reviewReorderShapeB is shape B of the 2026-11-30 review: a delivery and then an interrupted
// round's notice land while a call still waits for its result, so the out-of-band reorder draws the
// result first and moves both records one place later.
func reviewReorderShapeB() []Turn {
	calls := []byte(`[{"id":"c1","type":"function","function":{"name":"web_search","arguments":"{}"}}]`)
	return []Turn{
		{Seq: 1, Role: llm.RoleUser, Content: "cerca il meteo"},
		{Seq: 2, ParentSeq: 1, Role: llm.RoleAssistant, ToolCalls: calls},
		{Seq: 3, ParentSeq: 2, Role: llm.RoleAssistant, Content: "DELIVERY Buongiorno, ecco il promemoria delle 9."},
		{Seq: 4, ParentSeq: 3, Role: llm.RoleAssistant, Content: "NOTICE run interrupted"},
		{Seq: 5, ParentSeq: 4, Role: llm.RoleTool, ToolCallID: "c1", Content: "sunny"},
	}
}

// TestRebuildDisplayTurns_AMovedMessageKeepsItsOwnTurn: each moved message is drawn at the place it
// lands in and still names the turn it was rebuilt from, so a mark read by seq follows it.
func TestRebuildDisplayTurns_AMovedMessageKeepsItsOwnTurn(t *testing.T) {
	t.Parallel()
	got, err := rebuildDisplayTurns("conv", reviewReorderShapeB())
	if err != nil {
		t.Fatalf("rebuildDisplayTurns: %v", err)
	}
	type place struct{ seq, source int }
	var places []place
	for _, turn := range got {
		places = append(places, place{turn.Seq, turn.SourceSeq()})
	}
	if want := []place{{1, 1}, {2, 2}, {3, 5}, {4, 3}, {5, 4}}; !reflect.DeepEqual(places, want) {
		t.Fatalf("(place, source) = %v, want %v", places, want)
	}
	if got[4].Message.Content != "NOTICE run interrupted" {
		t.Fatalf("the notice is drawn at %+v, want the last place", got)
	}
}

// TestInterruptedByIndex_FollowsTheMovedNoticeAndOnlyAnAssistant: shape B's code lands on the
// notice, not on the delivery now drawn at the notice's old place; a code on a user turn marks
// nothing.
func TestInterruptedByIndex_FollowsTheMovedNoticeAndOnlyAnAssistant(t *testing.T) {
	t.Parallel()
	turns, err := rebuildDisplayTurns("conv", reviewReorderShapeB())
	if err != nil {
		t.Fatalf("rebuildDisplayTurns: %v", err)
	}
	marks := []InterruptedTurn{{Seq: 4, Reason: InterruptedUnavailable}, {Seq: 1, Reason: InterruptedStopped}}
	if got, want := interruptedByIndex(turns, marks), map[int]string{4: "unavailable"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("interruptedByIndex = %v, want %v (the notice's index alone)", got, want)
	}
}

// An edit of an earlier message lands between a turn's calls and the answer to one of them: it opens
// a branch, so it keeps its own place and its own parent, whatever is answered after it.
func TestRepairDisplayTurns_LeavesAnotherBranchWhereItIs(t *testing.T) {
	t.Parallel()
	calls := []llm.ToolCall{{ID: "D1", Type: "function"}, {ID: "D2", Type: "function"}}
	in := []DisplayTurn{
		displayTurn(1, 0, llm.Message{Role: llm.RoleUser, Content: "U1"}),
		displayTurn(2, 1, llm.Message{Role: llm.RoleAssistant, ToolCalls: calls}),
		displayTurn(3, 0, llm.Message{Role: llm.RoleUser, Content: "U1 edited"}),
		displayTurn(4, 3, llm.Message{Role: llm.RoleAssistant, Content: "A1"}),
		displayTurn(5, 2, llm.Message{Role: llm.RoleTool, ToolCallID: "D1", Content: "sent"}),
		displayTurn(6, 5, llm.Message{Role: llm.RoleTool, ToolCallID: "D2", Content: "sent"}),
	}
	for name, turns := range map[string][]DisplayTurn{"one answered": in[:5], "both answered": in} {
		kept := make(map[int]DisplayTurn)
		for _, turn := range repairDisplayTurns(turns) {
			kept[turn.Seq] = turn
		}
		if !reflect.DeepEqual(kept[3], in[2]) || !reflect.DeepEqual(kept[4], in[3]) {
			t.Errorf("%s: the edited branch = %+v, %+v; want it untouched", name, kept[3], kept[4])
		}
	}
}
