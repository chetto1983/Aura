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

// parkedWith is a parked turn at seq 2 with calls, then after, renumbered to follow it.
func parkedWith(t *testing.T, calls []llm.ToolCall, after ...Turn) []Turn {
	t.Helper()
	turns := []Turn{userTurn(1, "tidy up"), assistantCallsTurn(t, 2, calls...)}
	for _, turn := range after {
		turn.Seq, turn.ParentSeq = len(turns)+1, len(turns)
		turns = append(turns, turn)
	}
	return turns
}

func openAt2(ids ...string) map[OpenCall]struct{} {
	open := make(map[OpenCall]struct{}, len(ids))
	for _, id := range ids {
		open[OpenCall{AssistantSeq: 2, ToolCallID: id}] = struct{}{}
	}
	return open
}

// inOneLine is msgs in one line: "calls" for a turn with calls, "A=x" for A's result x, "lost:A" for
// its crash stand-in, and the content of any other message.
func inOneLine(msgs []llm.Message) string {
	words := make([]string, len(msgs))
	for i, m := range msgs {
		switch {
		case len(m.ToolCalls) > 0:
			words[i] = "calls"
		case m.Role == llm.RoleTool && strings.Contains(m.Content, "crash recovery"):
			words[i] = "lost:" + m.ToolCallID
		case m.Role == llm.RoleTool:
			words[i] = m.ToolCallID + "=" + m.Content
		default:
			words[i] = m.Content
		}
	}
	return strings.Join(words, " ")
}

// A record written out of band (a scheduled run's, a worker's) can land anywhere after a parked
// turn. The prelude appends the open calls' results after the loaded history, so the parked turn
// and the results it has must end it, and the records stay, ahead of it.
func TestRepairPutsARecordAheadOfATurnWithOpenCalls(t *testing.T) {
	t.Parallel()
	a, b, c := openCall("A", "read_notes"), openCall("B", "skill_manage"), openCall("C", "skill_manage")
	note, later := assistantTurn(0, "note"), assistantTurn(0, "later")
	for name, tc := range map[string]struct {
		calls []llm.ToolCall
		after []Turn
		open  []string
		want  string
	}{
		"a note, then a result":        {[]llm.ToolCall{a, b}, []Turn{note, toolTurn(0, "A", "a")}, []string{"B"}, "tidy up note calls A=a"},
		"a result, then a note":        {[]llm.ToolCall{a, b}, []Turn{toolTurn(0, "A", "a"), note}, []string{"B"}, "tidy up note calls A=a"},
		"two notes, no result":         {[]llm.ToolCall{a, b}, []Turn{note, later}, []string{"A", "B"}, "tidy up note later calls"},
		"a note between two results":   {[]llm.ToolCall{a, b, c}, []Turn{toolTurn(0, "A", "a"), note, toolTurn(0, "B", "b")}, []string{"C"}, "tidy up note calls A=a B=b"},
		"notes on both sides":          {[]llm.ToolCall{a, b}, []Turn{note, toolTurn(0, "A", "a"), later}, []string{"B"}, "tidy up note later calls A=a"},
		"a lost call beside an open":   {[]llm.ToolCall{a, b}, []Turn{note}, []string{"B"}, "tidy up note calls lost:A"},
		"the later call came first":    {[]llm.ToolCall{a, b}, []Turn{note, toolTurn(0, "B", "b")}, []string{"A"}, "tidy up note calls B=b"},
		"no open call, every result":   {[]llm.ToolCall{a, b}, []Turn{toolTurn(0, "A", "a"), note, toolTurn(0, "B", "b"), later}, nil, "tidy up calls A=a B=b note later"},
		"no open call, a missing one":  {[]llm.ToolCall{a, b}, []Turn{note, toolTurn(0, "A", "a"), later}, nil, "tidy up calls A=a lost:B note later"},
		"no open call, nothing landed": {[]llm.ToolCall{a, b}, []Turn{toolTurn(0, "A", "a"), toolTurn(0, "A", "twice")}, nil, "tidy up calls A=a lost:B"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := inOneLine(toMessages(repairManagedTurns(parkedWith(t, tc.calls, tc.after...), openAt2(tc.open...))))
			if got != tc.want {
				t.Fatalf("repaired = %q, want %q", got, tc.want)
			}
		})
	}
}

// A result is searched past records only up to the next turn with calls: ids repeat across rounds.
func TestRepairNeverTakesAResultFromALaterRound(t *testing.T) {
	t.Parallel()
	a := openCall("A", "read_notes")
	turns := parkedWith(t, []llm.ToolCall{a}, assistantTurn(0, "note"), assistantCallsTurn(t, 0, a), toolTurn(0, "A", "second"))
	if got, want := inOneLine(toMessages(repairManagedTurns(turns, nil))), "tidy up calls lost:A note calls A=second"; got != want {
		t.Fatalf("repaired = %q, want %q", got, want)
	}
}

// The history snapshot has no open calls: a card still to decide shows its stand-in, which the
// gateway hides. The other call's real answer must not turn into one because a record landed first.
func TestSnapshotShowsARealAnswerPastARecordWhileACardIsOpen(t *testing.T) {
	t.Parallel()
	turns := parkedWith(t, []llm.ToolCall{openCall("A", "read_notes"), openCall("B", "skill_manage")},
		assistantTurn(0, "note"), toolTurn(0, "A", "declined"))
	shown, err := rebuildDisplayTurns("conv", turns)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := inOneLine(DisplayMessages(shown)), "tidy up calls A=declined lost:B note"; got != want {
		t.Fatalf("snapshot = %q, want %q", got, want)
	}
	places := make([][3]int, len(shown))
	for i, turn := range shown {
		places[i] = [3]int{turn.Seq, turn.ParentSeq, turn.MovedFrom}
	}
	if want := [][3]int{{1, 0, 0}, {2, 1, 0}, {3, 2, 4}, {0, 2, 0}, {4, 3, 3}}; !reflect.DeepEqual(places, want) {
		t.Fatalf("places (seq, parent, moved from) = %v, want one chain %v", places, want)
	}
}
