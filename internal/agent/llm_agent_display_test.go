package agent

import (
	"testing"

	"github.com/chetto1983/aura/internal/agent/display"
	"github.com/chetto1983/aura/internal/llm"
)

const (
	firstSearch  = `{"results":[{"title":"A","url":"https://a.test/x"},{"title":"B","url":"https://b.test/y"}]}`
	secondSearch = `{"results":[{"title":"C","url":"https://c.test/z"}]}`
)

func searchedTurn(preview string) []llm.Message {
	call := llm.ToolCall{ID: "c1", Type: "function"}
	call.Function.Name = "web_search"
	call.Function.Arguments = `{"query":"q"}`
	return []llm.Message{
		{Role: llm.RoleUser, Content: "first"},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}},
		{Role: llm.RoleTool, ToolCallID: "c1", Content: FrameUntrustedPromptContent("web_search", preview)},
	}
}

// sourcesAfterSearch builds the run's agent, makes one more search and returns the list the
// model reads.
func sourcesAfterSearch(t *testing.T, turns []llm.Message) string {
	t.Helper()
	a := NewLlmAgent(LlmAgentConfig{SourceHistory: turns})
	if _, ok := a.deriveDisplay(display.PreviewInput{
		ToolCallID: "c2", ToolName: "web_search", ResultPreview: secondSearch,
	}); !ok {
		t.Fatal("the search was not recognized")
	}
	return a.sources.RenderSourceList()
}

// An approval ends the run and the answer starts another, in the same turn: without the
// earlier searches the model would number the next source 1 again.
func TestAResumedRunContinuesTheTurnsSources(t *testing.T) {
	want := "[1] A — https://a.test/x\n[2] B — https://b.test/y\n[3] C — https://c.test/z"
	if got := sourcesAfterSearch(t, searchedTurn(firstSearch)); got != want {
		t.Errorf("sources =\n%s\nwant\n%s", got, want)
	}
}

func TestANewQuestionStartsItsSourcesFromOne(t *testing.T) {
	turns := append(searchedTurn(firstSearch),
		llm.Message{Role: llm.RoleAssistant, Content: "It is so [2]."},
		llm.Message{Role: llm.RoleUser, Content: "second"})
	if got, want := sourcesAfterSearch(t, turns), "[1] C — https://c.test/z"; got != want {
		t.Errorf("sources =\n%s\nwant\n%s", got, want)
	}
}

// What the person writes while Aura works is a user row after a tool result: a run that resumes
// the turn later still goes on from the sources found before it.
func TestAMessageDuringTheWorkKeepsTheSources(t *testing.T) {
	turns := append(searchedTurn(firstSearch),
		llm.Message{Role: llm.RoleUser, Content: "only this year"},
		llm.Message{Role: llm.RoleUser, Content: "and in Italian"})
	want := "[1] A — https://a.test/x\n[2] B — https://b.test/y\n[3] C — https://c.test/z"
	if got := sourcesAfterSearch(t, turns); got != want {
		t.Errorf("sources =\n%s\nwant\n%s", got, want)
	}
}
