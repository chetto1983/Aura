package agent

import (
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/llm"
)

func TestAsksForChange(t *testing.T) {
	t.Parallel()
	registry := tools.NewRegistry()
	registry.Register(tools.TextResponse{})
	// A registered write and a registered read, so a call starting reaches Spec().Mutating both
	// ways instead of passing through the unknown-name branch (FW1 peer review, M7).
	registry.Register(&parkTool{spec: fixtureSpec("write_file", true)})
	registry.Register(&parkTool{spec: fixtureSpec("read_file", false)})
	asked := func(name string) *Event {
		var call llm.ToolCall
		call.Function.Name = name
		return &Event{LLMResponse: &LLMResponse{ToolCalls: []llm.ToolCall{call}}}
	}
	starting := func(name string) *Event {
		return &Event{Actions: Actions{ToolInvocation: &ToolInvocation{ToolName: name}}}
	}
	for _, tc := range []struct {
		name     string
		event    *Event
		registry *tools.Registry
		want     bool
	}{
		{name: "no call", event: &Event{}, registry: registry},
		{name: "a read the model asked for", event: asked("read_file"), registry: registry},
		{name: "the terminal the model asked for", event: asked("text_response"), registry: registry},
		{name: "a write the model asked for", event: asked("write_file"), registry: registry, want: true},
		{name: "a name the registry does not know", event: asked("web_search"), registry: registry, want: true},
		{name: "no registry", event: asked("text_response"), want: true},
		{name: "a write starting", event: starting("write_file"), registry: registry, want: true},
		{name: "a read starting", event: starting("read_file"), registry: registry},
		{name: "an unknown name starting", event: starting("web_search"), registry: registry, want: true},
	} {
		if got := tc.event.AsksForChange(tc.registry); got != tc.want {
			t.Errorf("%s: AsksForChange = %v, want %v", tc.name, got, tc.want)
		}
	}
}
