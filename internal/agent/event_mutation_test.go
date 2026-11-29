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
	asked := func(name string) *Event {
		var call llm.ToolCall
		call.Function.Name = name
		return &Event{LLMResponse: &LLMResponse{ToolCalls: []llm.ToolCall{call}}}
	}
	for _, tc := range []struct {
		name     string
		event    *Event
		registry *tools.Registry
		want     bool
	}{
		{name: "no call", event: &Event{}, registry: registry},
		{name: "a read the model asked for", event: asked("text_response"), registry: registry},
		{name: "a name the registry does not know", event: asked("web_search"), registry: registry, want: true},
		{name: "no registry", event: asked("text_response"), want: true},
		{name: "a call starting", event: &Event{Actions: Actions{ToolInvocation: &ToolInvocation{ToolName: "write_file"}}}, registry: registry, want: true},
	} {
		if got := tc.event.AsksForChange(tc.registry); got != tc.want {
			t.Errorf("%s: AsksForChange = %v, want %v", tc.name, got, tc.want)
		}
	}
}
