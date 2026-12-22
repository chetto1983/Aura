package agui

import (
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/agent/display"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/web"
)

func wantListed(t *testing.T, displays map[string]*display.Payload, call string, want ...string) {
	t.Helper()
	p := displays[call]
	if p == nil {
		t.Fatalf("call %s has no display", call)
	}
	got := make([]string, len(p.Sources))
	for i, s := range p.Sources {
		if s.Index != i+1 {
			t.Errorf("source %q is numbered %d at place %d", s.Title, s.Index, i+1)
		}
		got[i] = s.Title
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%s lists %v, want %v", call, got, want)
	}
}

func searchOf(call, title string) []llm.Message {
	return webSearchTurn(call, []web.Result{{Title: title, URL: "https://" + title + ".test"}})
}

// chained hangs msgs from parent as one chain, at seqs from first on.
func chained(first, parent int, msgs ...llm.Message) []conversations.DisplayTurn {
	out := make([]conversations.DisplayTurn, len(msgs))
	for i, m := range msgs {
		out[i] = conversations.DisplayTurn{Seq: first + i, ParentSeq: parent, Message: m}
		parent = first + i
	}
	return out
}

func questionThen(rest ...llm.Message) []llm.Message {
	return append([]llm.Message{{Role: llm.RoleUser, Content: "q"}}, rest...)
}

// A regenerated answer never saw what the answer it replaces had found, and going on with the
// first one later does not see the regenerated one's.
func TestReplayNumbersEachBranchOnItsOwn(t *testing.T) {
	turns := chained(1, 0, questionThen(searchOf("old", "a")...)...)
	turns = append(turns, chained(4, 1, append([]llm.Message{{Role: llm.RoleAssistant}}, searchOf("new", "b")...)...)...)
	turns = append(turns, chained(7, 3, searchOf("later", "c")...)...)

	got := rederiveDisplaysWithFacts(turns, "", nil, nil)
	wantListed(t, got, "old", "a")
	wantListed(t, got, "new", "b")
	wantListed(t, got, "later", "a", "c")
}

func TestReplayKeepsTheListAcrossMessagesSentDuringTheWork(t *testing.T) {
	hist := questionThen(searchOf("c1", "a")...)
	hist = append(hist, llm.Message{Role: llm.RoleUser, Content: "only this year"}, llm.Message{Role: llm.RoleUser, Content: "in Italian"})
	hist = append(hist, searchOf("c2", "b")...)

	wantListed(t, rederiveDisplaysWithFacts(linearTurns(hist), "", nil, nil), "c2", "a", "b")
}

// A pointer to a turn nobody draws falls back to the row before, as the message itself does.
func TestReplayOfADamagedPointerKeepsTheListBefore(t *testing.T) {
	turns := chained(1, 0, questionThen(searchOf("c1", "a")...)...)
	turns = append(turns, chained(4, 99, searchOf("c2", "b")...)...)

	wantListed(t, rederiveDisplaysWithFacts(turns, "", nil, nil), "c2", "a", "b")
}
