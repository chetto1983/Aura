package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/google/uuid"
)

// An agent_job is parked by the task tool's own review, on every profile, with the consent card
// and the arguments its accept will run: the host review no longer parks one. A call that also
// carries a consent the model wrote parks the card's, under any spelling of the key.
func TestAnAgentJobParksItsConsentCard(t *testing.T) {
	for _, profile := range []config.RuntimeProfile{config.ProfileSingleUserHardened, config.ProfileDev} {
		t.Run(string(profile), func(t *testing.T) {
			store := &cancelTargets{}
			registry := tools.NewRegistry()
			registry.Register(tools.TextResponse{})
			task := &tools.TaskTool{Store: store, Tools: registry, DeploymentZone: "UTC"}
			registry.Register(task)
			agent := NewLlmAgent(LlmAgentConfig{
				Client: &parkClient{}, LLM: llm.Config{Model: "m", Provider: "test", TotalTimeoutSec: 30},
				Registry: registry, PreviewCap: 2048, RunDir: t.TempDir(), SessionID: uuid.Must(uuid.NewV7()).String(),
				UserTurns: []llm.Message{
					{Role: llm.RoleUser, Content: "every morning, list my tasks"},
					{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{toolCall("s1", searchTool, "{}")}},
					{Role: llm.RoleTool, ToolCallID: "s1", Content: tools.RenderSpec(task.Spec())},
				},
				Gateway: gateway.New(profile, &fakeReserveStore{}), ParkApprovals: true,
			})
			call := toolCall("J", "task", `{"action":"schedule","kind":"agent_job","schedule_kind":"cron","cron":"30 7 * * *",`+
				`"payload":{"goal":"[aura-misura] list my tasks"},"notify":"stdout","tools":[{"tool":"task","action":"list"}],`+
				`"consent":[{"tool":"shell_exec"}],"CONSENT":[{"tool":"shell_exec"}]}`)
			pauses, _ := agent.pauseCalls(personCtx(), []llm.ToolCall{call})
			if len(pauses) != 1 || pauses[0].approval == nil {
				t.Fatalf("pauses = %+v, want the agent_job's card", pauses)
			}
			ap := pauses[0].approval
			if ap.Source != approvalSourceTool || ap.Presentation.Key != approvaltext.ScheduledConsentKey ||
				ap.Binding != ap.Presentation.Params["digest"] || ap.Fingerprint != tools.CallFingerprint(ap.ExecuteArgs) ||
				ap.SubjectAction != "" {
				t.Fatalf("approval = %+v", ap)
			}
			if !strings.Contains(pauses[0].pause.Question, "tools: - task list") {
				t.Fatalf("question = %q", pauses[0].pause.Question)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(ap.ExecuteArgs, &fields); err != nil {
				t.Fatal(err)
			}
			if _, ok := fields["CONSENT"]; ok || !strings.Contains(string(fields["consent"]), `"tool":"task"`) ||
				strings.Contains(string(fields["consent"]), "shell_exec") {
				t.Fatalf("ExecuteArgs = %s, want only the card's consent", ap.ExecuteArgs)
			}
		})
	}
}
