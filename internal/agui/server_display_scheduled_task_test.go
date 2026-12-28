package agui

import (
	"testing"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/display"
	"github.com/chetto1983/aura/internal/llm"
)

// Reopening a chat draws one card for each task its calls made, those stored before the card
// existed included, and none for the calls that made none.
func TestAReopenedChatHasACardForEachTaskItMade(t *testing.T) {
	t.Parallel()
	const first, second = "01a2b809-0ae9-70f3-a2ca-7c2534206164", "01a221d9-2502-7170-afd4-b4ae70dbd81c"
	call := func(id, args string) llm.ToolCall {
		c := llm.ToolCall{ID: id, Type: "function"}
		c.Function.Name, c.Function.Arguments = "task", args
		return c
	}
	result := func(id, text string) llm.Message {
		return llm.Message{Role: llm.RoleTool, ToolCallID: id, Content: agent.FrameUntrustedPromptContent("task", text)}
	}
	reminder := `{"action":"schedule","schedule_kind":"at","at":"2030-01-01T09:30:00Z","kind":"reminder","payload":{"text":"innaffia"}}`
	job := `{"action":"schedule","schedule_kind":"every","every_minutes":15,"kind":"agent_job","payload":{"goal":"calcola"}}`
	hist := []llm.Message{
		{Role: llm.RoleUser, Content: "fra 3 minuti ricordami, e calcola"},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
			call("made", reminder), call("refused", reminder), call("list", `{"action":"list"}`), call("job", job),
		}},
		result("made", "scheduled task "+first+" (kind=reminder, at 2030-01-01T09:30:00Z, risk=safe, status=active)"),
		result("refused", "error: task schedule: at must be in the future"),
		result("list", "no scheduled tasks"),
		result("job", "[Aura ran it with the destructive actions the operator approved on its card]\nscheduled task "+second+" (kind=agent_job, every 15m, risk=normal, status=active)"),
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call("waiting", job)}},
	}

	snap := projectDisplaySnapshotWithFacts(linearTurns(hist), "", nil, nil)

	got := map[string]display.ScheduledTask{}
	for _, m := range snap.Messages {
		for _, tc := range m.ToolCalls {
			if tc.Display != nil && tc.Display.Type == display.KindScheduledTask {
				got[tc.ID] = *tc.Display.ScheduledTask
			}
		}
	}
	want := map[string]display.ScheduledTask{
		"made": {TaskID: first, Kind: "reminder", Name: "innaffia", At: "2030-01-01T09:30:00Z"},
		"job":  {TaskID: second, Kind: "agent_job", Name: "calcola"},
	}
	if len(got) != len(want) || got["made"] != want["made"] || got["job"] != want["job"] {
		t.Fatalf("cards %+v, want %+v", got, want)
	}
}
