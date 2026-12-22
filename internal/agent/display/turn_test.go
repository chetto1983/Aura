package display

import (
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

// The list belongs to a question and to what Aura did for it. A message written while she works
// reaches her after a tool result, and starts nothing.
func TestOnlyANewQuestionStartsAnotherList(t *testing.T) {
	user := llm.Message{Role: llm.RoleUser, Content: "q"}
	answer := llm.Message{Role: llm.RoleAssistant, Content: "It is so [1]."}
	calls := llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "c1"}}}
	result := llm.Message{Role: llm.RoleTool, ToolCallID: "c1", Content: "ok"}
	system := llm.Message{Role: llm.RoleSystem, Content: "s"}

	for name, tc := range map[string]struct {
		after []llm.Message
		want  int
	}{
		"a question after an answer":             {[]llm.Message{answer, user}, 0},
		"a question that opens the conversation": {[]llm.Message{system, user}, 0},
		"a message during the work":              {[]llm.Message{calls, result, user}, 1},
		"two messages during the work":           {[]llm.Message{calls, result, user, user}, 1},
		"a message on calls without a result":    {[]llm.Message{calls, user}, 1},
		"a question once the work is answered":   {[]llm.Message{calls, result, user, answer, user}, 0},
		"the work itself":                        {[]llm.Message{calls, result, answer}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			turn := NewTurnSources()
			turn.List.Add(KindWebResult, "A", "https://a.test", "")
			for _, m := range tc.after {
				turn = turn.After(m)
			}
			if got := len(turn.List.Sources()); got != tc.want {
				t.Errorf("listed sources = %d, want %d", got, tc.want)
			}
		})
	}
}

// Two answers to one question start from the same list, and neither reads what the other found.
func TestAForkedListLeavesTheOriginalAlone(t *testing.T) {
	turn := NewTurnSources()
	turn.List.Add(KindWebResult, "A", "https://a.test", "")
	fork := turn.Fork()
	fork.List.Add(KindWebResult, "B", "https://b.test", "")
	fork.List.markFetch("https://a.test", "http_error status 403")

	if got := turn.List.Sources(); len(got) != 1 || got[0].Unread != "" {
		t.Errorf("original = %+v, want A alone, read", got)
	}
	if got := fork.List.Sources(); len(got) != 2 || got[1].Index != 2 {
		t.Errorf("fork = %+v, want A and B, numbered on", got)
	}
}

// A page longer than the preview reaches the decoder cut, or with a footer after its JSON. It
// was read all the same, so an earlier failure on its source no longer stands.
func TestALongPageReadAfterAFailureIsNoLongerUnread(t *testing.T) {
	const page = `{"title":"A","url":"https://a.test/x","content_md":"long`
	fetch := func(reg *Registry, preview string) (Payload, bool) {
		return NormalizeToolPreview(PreviewInput{
			ToolCallID: "f", ToolName: "web_fetch", Arguments: `{"url":"https://a.test/x"}`, ResultPreview: preview,
		}, reg)
	}
	listing := func() *Registry {
		reg := NewRegistry()
		reg.Add(KindWebResult, "A", "https://a.test/x", "")
		return reg
	}
	for name, tc := range map[string]struct {
		preview string
		read    bool
	}{
		"cut":               {page + "\n\n[output truncated: showing bytes 0-32000 of 90000]", true},
		"whole, and footer": {page + `","links":[]}` + "\n\n[full output also retained: 9000 bytes]", true},
		"refused":           {"The operator declined this call.", false},
		"still an error":    {`{"error":"http_error","status_code":500}`, false},
		"not a page":        {`{"note":"nothing"}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			reg := listing()
			if _, ok := fetch(reg, `{"error":"http_error","status_code":403}`); !ok {
				t.Fatal("the failed fetch was not recognized")
			}
			p, ok := fetch(reg, tc.preview)
			if read := reg.Sources()[0].Unread == ""; read != tc.read {
				t.Fatalf("read = %v, want %v", read, tc.read)
			}
			if tc.read && (!ok || p.Type != KindSources || len(p.Sources) != 1 || p.Sources[0].Unread != "") {
				t.Errorf("payload = %+v, %v; want the list with the page read", p, ok)
			}
		})
	}
	if _, ok := fetch(listing(), page); ok {
		t.Error("a long page that nobody had failed to read sent a list: nothing changed on it")
	}
}
