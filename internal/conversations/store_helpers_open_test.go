package conversations

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

func openCall(id, name string) llm.ToolCall {
	c := llm.ToolCall{ID: id, Type: "function"}
	c.Function.Name = name
	c.Function.Arguments = `{}`
	return c
}

func assistantCallsTurn(t *testing.T, seq int, calls ...llm.ToolCall) Turn {
	t.Helper()
	raw, err := json.Marshal(calls)
	if err != nil {
		t.Fatal(err)
	}
	return Turn{Seq: seq, ParentSeq: seq - 1, Role: llm.RoleAssistant, ToolCalls: raw}
}

func toolTurn(seq int, callID, content string) Turn {
	return Turn{Seq: seq, ParentSeq: seq - 1, Role: llm.RoleTool, ToolCallID: callID, Content: content}
}

func toolMessagesFor(msgs []llm.Message, callID string) []llm.Message {
	var out []llm.Message
	for _, m := range msgs {
		if m.Role == llm.RoleTool && m.ToolCallID == callID {
			out = append(out, m)
		}
	}
	return out
}

// An accepted call of the parked turn has its result still to come: the repair gives it no
// stand-in, so the model reads only the result the continuation's prelude appends.
func TestRepairGivesNoStandInToAnOpenCall(t *testing.T) {
	t.Parallel()
	turns := []Turn{
		userTurn(1, "tidy up"),
		assistantCallsTurn(t, 2, openCall("A", "read_notes"), openCall("G", "skill_manage")),
		toolTurn(3, "A", "ran read_notes"),
	}
	got := toMessages(repairManagedTurns(turns, map[OpenCall]struct{}{{AssistantSeq: 2, ToolCallID: "G"}: {}}))
	if want := toMessages(turns); !reflect.DeepEqual(got, want) {
		t.Fatalf("repaired = %+v\nwant the turns as they are %+v", got, want)
	}
}

func TestRepairStillRecoversAClosedDanglingCall(t *testing.T) {
	t.Parallel()
	turns := []Turn{
		userTurn(1, "tidy up"),
		assistantCallsTurn(t, 2, openCall("A", "read_notes"), openCall("G", "skill_manage")),
		toolTurn(3, "A", "ran read_notes"),
	}
	got := toMessages(repairManagedTurns(turns, nil))
	stand := toolMessagesFor(got, "G")
	if len(stand) != 1 || !strings.Contains(stand[0].Content, "crash recovery") {
		t.Fatalf("G's answers = %+v, want the crash stand-in", stand)
	}
}

// Call ids repeat across rounds, so the open call is the call of one assistant turn: G
// dangling at seq 4 is a crash and gets its stand-in; G open at seq 9 gets none.
func TestRepairKeysTheOpenCallByItsTurn(t *testing.T) {
	t.Parallel()
	turns := []Turn{
		userTurn(1, "first"),
		assistantCallsTurn(t, 2, openCall("G", "skill_manage")),
		assistantTurn(3, "[run interrupted]"),
		assistantCallsTurn(t, 4, openCall("G", "skill_manage")),
		userTurn(5, "second"),
		assistantCallsTurn(t, 9, openCall("A", "read_notes"), openCall("G", "skill_manage")),
		toolTurn(10, "A", "ran read_notes"),
	}
	got := toMessages(repairManagedTurns(turns, map[OpenCall]struct{}{{AssistantSeq: 9, ToolCallID: "G"}: {}}))
	answers := toolMessagesFor(got, "G")
	// seq 2 and seq 4 each get their stand-in; seq 9 gets none.
	if len(answers) != 2 {
		t.Fatalf("G's answers = %+v, want the stand-ins of seq 2 and seq 4 only", answers)
	}
	last := got[len(got)-1]
	if last.Role != llm.RoleTool || last.ToolCallID != "A" {
		t.Fatalf("the parked turn ends with %+v, want A's result and nothing for G", last)
	}
}

// A continuation without a message reads the memory block before the parked turn (P1): its
// prelude appends the open calls' results after that turn, so a block appended at the end would
// sit between the turn and its results.
func TestTransientContextGoesBeforeTheParkedTurn(t *testing.T) {
	t.Parallel()
	turns := []Turn{
		userTurn(1, "tidy up"),
		assistantCallsTurn(t, 2, openCall("A", "read_notes"), openCall("G", "skill_manage")),
		toolTurn(3, "A", "ran read_notes"),
	}
	enc, err := encoder()
	if err != nil {
		t.Fatal(err)
	}
	cfg := ContextConfig{
		ContextWindow:    128_000,
		OpenToolCalls:    map[OpenCall]struct{}{{AssistantSeq: 2, ToolCallID: "G"}: {}},
		TransientContext: &TransientContext{Content: "memory", BeforeParkedTurn: true},
	}
	got, err := applyContextLadder(context.Background(), "conv", turns, cfg, enc, &fakeRotEmitter{})
	if err != nil {
		t.Fatal(err)
	}
	roles := make([]string, len(got))
	for i, m := range got {
		roles[i] = m.Role + ":" + m.Content
	}
	want := []string{"user:tidy up", "user:memory", "assistant:", "tool:ran read_notes"}
	if !reflect.DeepEqual(roles, want) {
		t.Fatalf("messages = %q, want %q", roles, want)
	}
}

// The model context and the display draw the same pairs from the same turns when no call is
// open: moving the managed repair before toMessages changed nothing it emits.
func TestManagedAndDisplayRepairAgree(t *testing.T) {
	t.Parallel()
	turns := []Turn{
		userTurn(1, "U1"),
		assistantCallsTurn(t, 2, openCall("c1", "web_search"), openCall("c2", "web_fetch")),
		toolTurn(3, "c2", "fetched"),
		toolTurn(4, "stray", "orphan"),
		userTurn(5, "U2"),
		assistantCallsTurn(t, 6, openCall("c3", "run_python")),
		assistantTurn(7, "scheduled run record"),
		toolTurn(8, "c3", "ran"),
	}
	enc, err := encoder()
	if err != nil {
		t.Fatal(err)
	}
	managed, err := applyContextLadder(context.Background(), "conv", turns, ContextConfig{ContextWindow: 128_000}, enc, &fakeRotEmitter{})
	if err != nil {
		t.Fatal(err)
	}
	display, err := rebuildDisplayTurns("conv", turns)
	if err != nil {
		t.Fatal(err)
	}
	if shown := DisplayMessages(display); !reflect.DeepEqual(shown, managed) {
		t.Fatalf("display and model context differ:\ndisplay %+v\n  model %+v", shown, managed)
	}
}
