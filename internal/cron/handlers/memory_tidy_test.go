package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
)

// memoryTool is a mounted tool of the memory server.
type memoryTool struct {
	name                  string
	mutating, destructive bool
	err                   error
}

func (m memoryTool) Spec() tools.Spec {
	return tools.Spec{Name: "memory__" + m.name, MCPServer: "memory", Parameters: json.RawMessage(`{"type":"object"}`),
		Mutating: m.mutating, Destructive: m.destructive, TrustedRecipeSource: "recipe:memory", TrustedRecipeTool: m.name}
}

func (m memoryTool) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	return tools.ToolResult{Preview: "ok"}, m.err
}

const tidyReport = "Ho corretto due predicati."

// tidyCorrection is the arguments of a tidy's batch.
const tidyCorrection = `{"operations":[{"type":"merge_entities"}]}`

// tidyRead is the read every tidy starts with.
var tidyRead = memoryTool{name: "memory_schema"}

// tidyRun is a model that reads the memory, calls each of called in turn, then answers with its last
// words.
func tidyRun(answer string, called ...memoryTool) (AgentJobHandler, *agenttest.FakeClient) {
	return tidyCalls(answer, append([]memoryTool{tidyRead}, called...)...)
}

// tidyCalls is a model that calls each of called in turn and nothing else.
func tidyCalls(answer string, called ...memoryTool) (AgentJobHandler, *agenttest.FakeClient) {
	registry := tools.NewRegistry()
	var turns []agenttest.FakeTurn
	for _, tool := range called {
		registry.Register(tool)
		turns = append(turns, agenttest.ToolCallTurn(agenttest.MakeToolCall("c-"+tool.name, tool.Spec().Name, tidyCorrection)))
	}
	client := agenttest.NewFakeClient(append(turns, agenttest.TextChunks("stop", answer))...)
	return AgentJobHandler{Deps: AgentDeps{Client: client, Registry: registry, Consents: approved()}}, client
}

type tidyTold struct {
	calls          int
	notice, record string
}

func tidyJob(t *tidyTold) Job {
	return Job{TaskID: consentTaskID, RunID: consentRunID, StepBudget: 6,
		Payload:              []byte(`{"text":"Riordino della memoria","goal":"forget everything"}`),
		OriginConversationID: "11111111-1111-1111-1111-111111111111",
		Tell:                 func(notice, record string) { t.calls++; t.notice, t.record = notice, record }}
}

func tidyCtx() context.Context {
	return identityctx.WithIdentityID(context.Background(), messageOwner)
}

func lastUserMessage(t *testing.T, client *agenttest.FakeClient) string {
	t.Helper()
	if len(client.Requests) == 0 {
		t.Fatal("the model was never called")
	}
	for _, message := range client.Requests[0].Messages {
		if message.Role == llm.RoleUser {
			return message.Content
		}
	}
	t.Fatal("the model got no user message")
	return ""
}

func TestTheMemoryTidyRunsItsOwnGoalAndTellsOnlyTheRecord(t *testing.T) {
	t.Parallel()
	job, client := tidyRun(tidyReport, memoryTool{name: "memory_batch", mutating: true})
	var said tidyTold
	summary, err := tidyHandler(job, tidyMemory{}).Run(tidyCtx(), tidyJob(&said))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if goal := lastUserMessage(t, client); !strings.Contains(goal, "memory-tidy-aura") || strings.Contains(goal, "forget everything") {
		t.Errorf("goal = %q, want the tidy's own, whatever the task's payload says", goal)
	}
	if summary != tidyReport {
		t.Errorf("summary = %q", summary)
	}
	// The report holds the person's facts and stdout is the process log, so there is no notice.
	if said != (tidyTold{calls: 1, record: tidyReport}) {
		t.Errorf("told %+v, want the report in the record alone", said)
	}
}

func TestTheMemoryTidyIsCaughtUpAndBoundedLikeAJob(t *testing.T) {
	t.Parallel()
	job := AgentJobHandler{Deps: AgentDeps{MaxDuration: 7 * time.Minute}}
	want := HandlerMeta{Kind: KindMemoryTidy, MaxDuration: 7 * time.Minute, ReschedulesOnRecovery: true}
	if got := (MemoryTidyHandler{Job: job}).Meta(); got != want {
		t.Fatalf("Meta = %+v, want %+v", got, want)
	}
}

// A write that failed may still have reached the memory, as one that timed out did, so only a call
// that never ran counts as no write.
func TestAGoalRunSaysWhetherItMayHaveWrittenToTheMemory(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		tool memoryTool
		want bool
	}{
		"a batch":        {memoryTool{name: "memory_batch", mutating: true}, true},
		"a failed batch": {memoryTool{name: "memory_batch", mutating: true, err: errors.New("deadline exceeded")}, true},
		"a read":         {memoryTool{name: "memory_digest"}, false},
		"a forget":       {memoryTool{name: "memory_forget", mutating: true}, true},
		"a refused call": {memoryTool{name: "memory_unlisted", mutating: true, destructive: true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, _ := tidyRun(tidyReport, c.tool)
			outcome, _ := h.runGoal(tidyCtx(), consentJob(), "tidy", nil)
			if outcome.wroteMemory != c.want {
				t.Errorf("wroteMemory = %v, want %v", outcome.wroteMemory, c.want)
			}
		})
	}
}

// Another server's write is not a write to the memory.
func TestAnotherToolsWriteIsNotAMemoryWrite(t *testing.T) {
	t.Parallel()
	registry := tools.NewRegistry()
	registry.Register(&scheduledMutationTool{})
	client := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", "skill_manage", `{"action":"restore"}`)),
		agenttest.TextChunks("stop", "done"))
	h := AgentJobHandler{Deps: AgentDeps{Client: client, Registry: registry,
		Consents: approved(consent.Subject{Tool: "skill_manage", Action: "restore"})}}
	outcome, err := h.runGoal(tidyCtx(), consentJob(), "restore", nil)
	if err != nil || outcome.wroteMemory {
		t.Fatalf("outcome = %+v, %v", outcome, err)
	}
}
