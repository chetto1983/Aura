package display

import (
	"maps"
	"slices"

	"github.com/chetto1983/aura/internal/llm"
)

// TurnSources is the source list at one point of a conversation. It is the one rule for which
// list an answer's numbers belong to: a run that resumes a turn and a replay both walk the
// messages with After, so they number alike. web/src/chat/displays/answerSources.ts reads the
// same boundary from the drawn messages.
type TurnSources struct {
	List *Registry
	// working is true while the last message that is not the person's leaves work open: calls, or
	// a result Aura has not answered from yet.
	working bool
}

// NewTurnSources is the empty list a conversation starts with.
func NewTurnSources() TurnSources { return TurnSources{List: NewRegistry()} }

// After is the list once m follows. A question starts a new one. What the person writes while
// Aura works follows a tool result, not an answer, and the turn's list goes on.
func (t TurnSources) After(m llm.Message) TurnSources {
	switch m.Role {
	case llm.RoleUser:
		if !t.working {
			return NewTurnSources()
		}
	case llm.RoleTool:
		t.working = true
	case llm.RoleAssistant:
		t.working = len(m.ToolCalls) > 0
	}
	return t
}

// Fork is t over a copy of its list, for a branch that adds to it.
func (t TurnSources) Fork() TurnSources {
	t.List = &Registry{byURL: maps.Clone(t.List.byURL), items: slices.Clone(t.List.items)}
	return t
}
