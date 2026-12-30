package conversations

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

func callsOf(name string, ids ...string) llm.Message {
	m := llm.Message{Role: llm.RoleAssistant}
	for _, id := range ids {
		call := llm.ToolCall{ID: id, Type: "function"}
		call.Function.Name = name
		m.ToolCalls = append(m.ToolCalls, call)
	}
	return m
}

func retainedPage(id string, size int) llm.Message {
	return llm.Message{Role: llm.RoleTool, ToolCallID: id, Content: strings.Repeat("p", size) +
		fmt.Sprintf("\n\n%s %d bytes, page it back with read_tool_output(tool_call_id=%q)]", retainedFooterMarker, size, "spill-"+id)}
}

func TestLightenToolResultsReplacesTheOldestThatCanBePagedBack(t *testing.T) {
	in := []llm.Message{
		{Role: llm.RoleUser, Content: "compare"},
		callsOf("web_fetch", "a"), retainedPage("a", 10_000),
		callsOf(toolSearchName, "t"), retainedPage("t", 10_000),
		callsOf("web_search", "s"), {Role: llm.RoleTool, ToolCallID: "s", Content: "a small result, on no file"},
		callsOf("web_fetch", "m"), retainedPage("m", 10_000),
		callsOf("web_fetch", "b"), retainedPage("b", 10_000),
		callsOf("web_fetch", "c", "d"), retainedPage("c", 10_000), retainedPage("d", 10_000),
	}
	marked := func(content string) bool { return content == in[8].Content }
	out, replaced := LightenToolResults(in, 31_000, marked)
	if replaced != 1 {
		t.Fatalf("replaced %d results, want only the oldest page", replaced)
	}
	pointer := out[2].Content
	for _, want := range []string{"web_fetch", evictedResultMarker, `read_tool_output(tool_call_id="spill-a")`} {
		if !strings.Contains(pointer, want) {
			t.Fatalf("pointer = %q, want %q in it", pointer, want)
		}
	}
	for i := range in {
		if i != 2 && out[i].Content != in[i].Content {
			t.Fatalf("message %d was changed: %q", i, out[i].Content)
		}
	}
	if !strings.HasPrefix(in[2].Content, "ppp") {
		t.Fatal("the input was changed")
	}
	if _, again := LightenToolResults(out, 31_000, marked); again != 0 {
		t.Fatalf("a second pass replaced %d results", again)
	}
}

// A round of parallel reads may be larger than what is kept: the model has not read it yet.
func TestLightenToolResultsLeavesWhatTheModelHasNotRead(t *testing.T) {
	in := []llm.Message{callsOf("web_fetch", "a", "b"), retainedPage("a", 50_000), retainedPage("b", 50_000)}
	if _, replaced := LightenToolResults(in, 10, func(string) bool { return false }); replaced != 0 {
		t.Fatalf("replaced %d unread results", replaced)
	}
}

func TestNearlyFullBelievesTheProviderCount(t *testing.T) {
	cfg := llm.Config{ContextWindow: 200_000, MaxOutputTokens: 32_768}
	history := []llm.Message{{Role: llm.RoleUser, Content: strings.Repeat("x", 90_000)}}
	limit := finalRequestCap(cfg)
	for _, tc := range []struct {
		name string
		last RequestSize
		keep int
		want bool
	}{
		{"no count yet, a small text", RequestSize{}, limit * 3 / 4, false},
		{"counted under the share", RequestSize{Tokens: limit * 70 / 100, Bytes: 90_000}, 90_000 * 25 / 70, false},
		{"counted over the share", RequestSize{Tokens: limit * 76 / 100, Bytes: 90_000}, 90_000 * 25 / 76, true},
		{"under it, and new pages since", RequestSize{Tokens: limit * 70 / 100, Bytes: 50_000}, 50_000 * 25 / 70, true},
	} {
		keep, full := NearlyFull(history, tc.last, cfg)
		if full != tc.want || keep < tc.keep-1 || keep > tc.keep+1 {
			t.Errorf("%s: keep=%d full=%v, want %d %v", tc.name, keep, full, tc.keep, tc.want)
		}
	}
	if _, full := NearlyFull(history, RequestSize{Tokens: 1 << 30}, llm.Config{}); full {
		t.Error("a client with no window was called full")
	}
}
