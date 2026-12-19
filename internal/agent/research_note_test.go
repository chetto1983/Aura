package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/llm"
)

const researchNoteNeedle = "This is your fourth search in this turn."

// noteTag matches the runtime's nonce-marked note, the channel <steer_channel> declares.
var noteTag = regexp.MustCompile(`(?s)\n<aura_note nonce="[0-9a-f]{16}">This is your fourth search in this turn\..*</aura_note>\z`)

// namedTool stands in for document_search, web_search and swarm_spawn: only the name matters here.
type namedTool struct{ name string }

func (n namedTool) Spec() tools.Spec {
	return tools.Spec{
		Name: n.name, Summary: n.name, Description: n.name,
		Parameters: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`),
	}
}

func (n namedTool) Execute(ctx context.Context, raw json.RawMessage) (tools.ToolResult, error) {
	return tools.NewResult(ctx, n.name+":"+string(raw))
}

func researchRegistry(withSwarm bool) *tools.Registry {
	r := tools.NewRegistry()
	r.Register(tools.TextResponse{})
	r.Register(&echoTool{})
	r.Register(namedTool{name: "document_search"})
	r.Register(namedTool{name: "web_search"})
	if withSwarm {
		r.Register(namedTool{name: "swarm_spawn"})
	}
	return r
}

func search(id, name string) llm.ToolCall {
	return agenttest.MakeToolCall(id, name, fmt.Sprintf(`{"q":%q}`, id))
}

// runResearch plays one tool-call round per batch, then a final text_response, and returns the
// IDs of the tool messages carrying the note in the last request. The note is for the model only:
// a live card and a reopened one show the tool's own output.
func runResearch(t *testing.T, reg *tools.Registry, hooks *agent.HookManager, batches ...[]llm.ToolCall) []string {
	t.Helper()
	turns := make([]agenttest.FakeTurn, 0, len(batches)+1)
	for _, b := range batches {
		turns = append(turns, agenttest.ToolCallTurn(b...))
	}
	turns = append(turns, agenttest.ToolCallTurn(textResponseCall("final", "done")))
	fc := agenttest.NewFakeClient(turns...)
	a := agent.NewLlmAgent(agent.LlmAgentConfig{
		Client:      fc,
		LLM:         llm.Config{Model: "m", Provider: "p", TotalTimeoutSec: 30},
		Registry:    reg,
		PreviewCap:  4096,
		RunDir:      t.TempDir(),
		SessionID:   "research-note",
		UserTurns:   []llm.Message{{Role: llm.RoleUser, Content: "search my documents"}},
		HookManager: hooks,
	})
	evs, err := collect(a.Run(newIC(t, agent.BudgetOptions{MaxSteps: new(25)})))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	var noted []string
	for _, m := range fc.Requests[len(fc.Requests)-1].Messages {
		if m.Role != llm.RoleTool {
			continue
		}
		if strings.Contains(m.Content, researchNoteNeedle) {
			if !noteTag.MatchString(m.Content) || strings.Contains(m.Content, "ignore") {
				t.Fatalf("the note on %s is not one nonce-marked aura_note at the end, without an opt-out: %q", m.ToolCallID, m.Content)
			}
			noted = append(noted, m.ToolCallID)
		}
		if shown := agent.PlainToolOutput(m.Content); strings.Contains(shown, researchNoteNeedle) || strings.Contains(shown, "<tool_output") || strings.Contains(shown, "<aura_note") {
			t.Fatalf("a reopened card for %s shows %q, want the tool's own output", m.ToolCallID, shown)
		}
	}
	for _, ev := range evs {
		if ti := ev.Actions.ToolInvocation; ti != nil && ti.Event == agent.ToolInvocationEnd && strings.Contains(ti.ResultPreview, researchNoteNeedle) {
			t.Fatalf("the live card for %s shows the note", ti.ToolCallID)
		}
	}
	return noted
}

func oneEach(calls ...llm.ToolCall) [][]llm.ToolCall {
	out := make([][]llm.ToolCall, len(calls))
	for i, c := range calls {
		out[i] = []llm.ToolCall{c}
	}
	return out
}

func assertNoted(t *testing.T, noted []string, want ...string) {
	t.Helper()
	if !slices.Equal(noted, want) {
		t.Fatalf("note in the next request on %v, want %v", noted, want)
	}
}

func TestResearchNoteOnTheFourthSearch(t *testing.T) {
	noted := runResearch(t, researchRegistry(true), nil, oneEach(
		search("c1", "document_search"), search("c2", "document_search"),
		search("c3", "document_search"), search("c4", "document_search"))...)
	assertNoted(t, noted, "c4")
}

func TestResearchNoteCountsWebSearch(t *testing.T) {
	noted := runResearch(t, researchRegistry(true), nil, oneEach(
		search("c1", "document_search"), search("c2", "document_search"),
		search("c3", "web_search"), search("c4", "web_search"))...)
	assertNoted(t, noted, "c4")
}

func TestResearchNoteOncePerRun(t *testing.T) {
	noted := runResearch(t, researchRegistry(true), nil, oneEach(
		search("c1", "document_search"), search("c2", "document_search"), search("c3", "document_search"),
		search("c4", "document_search"), search("c5", "document_search"), search("c6", "document_search"))...)
	assertNoted(t, noted, "c4")
}

func TestResearchNoteNeedsSwarmSpawn(t *testing.T) {
	noted := runResearch(t, researchRegistry(false), nil, oneEach(
		search("c1", "document_search"), search("c2", "document_search"),
		search("c3", "document_search"), search("c4", "document_search"))...)
	assertNoted(t, noted)
}

func TestResearchNoteParallelBatch(t *testing.T) {
	noted := runResearch(t, researchRegistry(true), nil, []llm.ToolCall{
		search("c1", "document_search"), search("c2", "document_search"), search("c3", "document_search"),
		search("c4", "document_search"), search("c5", "document_search"),
	})
	assertNoted(t, noted, "c4")
}

func TestResearchNoteIgnoresOtherTools(t *testing.T) {
	noted := runResearch(t, researchRegistry(true), nil, oneEach(
		search("c1", "document_search"), search("e1", "echo"), search("c2", "document_search"),
		search("e2", "echo"), search("c3", "document_search"), search("e3", "echo"))...)
	assertNoted(t, noted)
}

func TestResearchNoteSkipsVetoedSearch(t *testing.T) {
	veto := &recordingHook{beforeTool: func(_ context.Context, call llm.ToolCall) (*agent.ToolHookResult, error) {
		if call.ID != "c2" {
			return nil, nil
		}
		res := tools.ToolResult{Preview: "vetoed", Bytes: len("vetoed")}
		return &agent.ToolHookResult{Result: &res}, nil
	}}
	noted := runResearch(t, researchRegistry(true), agent.NewHookManager(veto), oneEach(
		search("c1", "document_search"), search("c2", "document_search"), search("c3", "document_search"),
		search("c4", "document_search"), search("c5", "document_search"))...)
	assertNoted(t, noted, "c5")
}

// The dedup window is 3 (AURA_LOOP_DEDUP_WINDOW): the third identical search is suppressed.
func TestResearchNoteSkipsSuppressedDuplicate(t *testing.T) {
	same := func(id string) llm.ToolCall { return agenttest.MakeToolCall(id, "document_search", `{"q":"same"}`) }
	noted := runResearch(t, researchRegistry(true), nil, oneEach(
		same("c1"), same("c2"), same("c3"),
		search("c4", "document_search"), search("c5", "document_search"))...)
	assertNoted(t, noted, "c5")
}
