package agent

import (
	"context"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/google/uuid"
)

// cancelTargets is a task store holding the tasks a cancel reads; nothing else is reached.
type cancelTargets struct {
	tasks   map[string]tools.ScheduledTask
	cancels int
}

func (s *cancelTargets) CreateScheduledTask(context.Context, tools.CreateTaskInput) (tools.ScheduledTask, error) {
	return tools.ScheduledTask{}, nil
}
func (*cancelTargets) ListScheduledTasks(context.Context) ([]tools.ScheduledTask, error) {
	return nil, nil
}
func (s *cancelTargets) CancelTarget(_ context.Context, id string) (tools.ScheduledTask, error) {
	return s.tasks[id], nil
}
func (s *cancelTargets) CancelScheduledTask(context.Context, string) error {
	s.cancels++
	return nil
}
func (*cancelTargets) RunScheduledTaskNow(context.Context, string) error { return nil }
func (*cancelTargets) PauseScheduledTask(context.Context, string) error  { return nil }
func (*cancelTargets) ResumeScheduledTask(context.Context, string) (time.Time, error) {
	return time.Time{}, nil
}
func (*cancelTargets) ListTaskRuns(context.Context, string, int) ([]tools.TaskRun, error) {
	return nil, nil
}

// AM-4: the cancel review runs in pauseCalls with the call's own context, so the conversation's
// own task does not park, and another conversation's task parks with the task tool's own card.
func TestOwnCancelNeedsNoReview(t *testing.T) {
	sessionID := uuid.Must(uuid.NewV7()).String()
	store := &cancelTargets{tasks: map[string]tools.ScheduledTask{
		"t-own":     {ID: "t-own", Kind: "reminder", ScheduleKind: "at", Payload: `{"text":"mine"}`, OriginConversationID: sessionID},
		"t-foreign": {ID: "t-foreign", Kind: "reminder", ScheduleKind: "at", Payload: `{"text":"theirs"}`, OriginConversationID: "conv-other"},
	}}
	task := &tools.TaskTool{Store: store}
	registry := tools.NewRegistry()
	registry.Register(tools.TextResponse{})
	registry.Register(task)
	agent := NewLlmAgent(LlmAgentConfig{
		Client: &parkClient{}, LLM: llm.Config{Model: "m", Provider: "test", TotalTimeoutSec: 30},
		Registry: registry, PreviewCap: 2048, RunDir: t.TempDir(), SessionID: sessionID,
		UserTurns: []llm.Message{
			{Role: llm.RoleUser, Content: "cancel those reminders"},
			{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("s1", searchTool, "{}")}},
			{Role: llm.RoleTool, ToolCallID: "s1", Content: tools.RenderSpec(task.Spec())},
		},
		Gateway: gateway.New(config.ProfileSingleUserHardened, &fakeReserveStore{}), ParkApprovals: true,
	})

	own := toolCall("O", "task", `{"action":"cancel","task_id":"t-own"}`)
	if pauses, _ := agent.pauseCalls(personCtx(), []llm.ToolCall{own}); len(pauses) != 0 {
		t.Fatalf("the conversation's own task parked: %+v", pauses)
	}

	foreign := toolCall("F", "task", `{"action":"cancel","task_id":"t-foreign"}`)
	pauses, _ := agent.pauseCalls(personCtx(), []llm.ToolCall{foreign})
	if len(pauses) != 1 || pauses[0].approval == nil {
		t.Fatalf("pauses = %+v, want the foreign cancel parked", pauses)
	}
	ap := pauses[0].approval
	if ap.Source != approvalSourceTool || ap.ToolName != "task" || ap.Presentation.Key != approvaltext.TaskCancelKey ||
		ap.Presentation.Params["task"] != "t-foreign" || len(ap.Binding) != 64 || ap.Binding != ap.Presentation.Params["digest"] {
		t.Fatalf("approval = %+v, want the task cancel card bound to its digest", ap)
	}
	if string(ap.ExecuteArgs) != foreign.Function.Arguments || ap.Fingerprint != tools.CallFingerprint(ap.ExecuteArgs) || ap.RanNote != "" {
		t.Fatalf("ExecuteArgs %s, note %q; want the model's call as written", ap.ExecuteArgs, ap.RanNote)
	}
	if store.cancels != 0 {
		t.Fatalf("the park cancelled %d tasks", store.cancels)
	}
}
