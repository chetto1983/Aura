package agui

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/google/uuid"
)

// #300: a park round streams ParkedTurn, then the siblings that run, then every card. The wire
// carries both siblings' tool frames, nothing for ParkedTurn (it is the runner's commit, not a
// frame), and one RUN_FINISHED whose interrupt names both cards in the model's order.
func TestTranslatorEndsAParkRoundWithEveryCard(t *testing.T) {
	parked := &agent.Event{RequestID: uuid.Must(uuid.NewV7()), Actions: agent.Actions{ParkedTurn: &agent.ParkedTurn{
		Calls: []llm.ToolCall{{ID: "S1"}, {ID: "G1"}, {ID: "S2"}, {ID: "G2"}},
	}}}
	out := collect(t, "thread-1", "run-1", &fixedIDGen{}, []*agent.Event{
		parked,
		toolStart("S1", "read_notes", `{}`), toolEnd("S1", "read_notes", "notes"),
		toolStart("S2", "read_notes", `{}`), toolEnd("S2", "read_notes", "more notes"),
		pauseEvent("G1", "Approve skill_manage?", "approval"),
		pauseEvent("G2", "Approve skill_manage?", "approval"),
	})

	for _, id := range []string{"S1", "S2"} {
		if !slices.ContainsFunc(out, func(ev events.Event) bool { return toolFrameOf(ev) == id }) {
			t.Fatalf("no tool frame for sibling %s in %v", id, typesOf(out))
		}
	}
	for _, id := range []string{"G1", "G2"} {
		if slices.ContainsFunc(out, func(ev events.Event) bool { return toolFrameOf(ev) == id }) {
			t.Fatalf("the parked call %s got a tool frame: %v", id, typesOf(out))
		}
	}
	if got := countType(out, "RUN_FINISHED"); got != 1 {
		t.Fatalf("RUN_FINISHED = %d, want 1", got)
	}
	raw, err := json.Marshal(out[len(out)-1])
	if err != nil {
		t.Fatal(err)
	}
	var fin struct {
		Outcome struct {
			Type       string `json:"type"`
			Interrupts []struct {
				ToolCallID string `json:"toolCallId"`
			} `json:"interrupts"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal(raw, &fin); err != nil {
		t.Fatal(err)
	}
	if fin.Outcome.Type != "interrupt" || len(fin.Outcome.Interrupts) != 2 ||
		fin.Outcome.Interrupts[0].ToolCallID != "G1" || fin.Outcome.Interrupts[1].ToolCallID != "G2" {
		t.Fatalf("outcome = %+v, want an interrupt naming G1 then G2", fin.Outcome)
	}
}

// toolFrameOf is the tool call a TOOL_CALL_* frame belongs to, "" for any other frame.
func toolFrameOf(ev events.Event) string {
	switch e := ev.(type) {
	case *events.ToolCallStartEvent:
		return e.ToolCallID
	case *events.ToolCallEndEvent:
		return e.ToolCallID
	case *events.ToolCallResultEvent:
		return e.ToolCallID
	default:
		return ""
	}
}
