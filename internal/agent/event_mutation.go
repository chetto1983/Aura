package agent

import "github.com/chetto1983/aura/internal/agent/tools"

// AsksForChange reports whether the event announces a call that may change state: one the
// model asked for, or one starting. A name registry does not know, or no registry at all,
// counts: a retry must never assume a call left nothing behind.
func (e *Event) AsksForChange(registry *tools.Registry) bool {
	var names []string
	if e.LLMResponse != nil {
		for _, call := range e.LLMResponse.ToolCalls {
			names = append(names, call.Function.Name)
		}
	}
	if inv := e.Actions.ToolInvocation; inv != nil {
		names = append(names, inv.ToolName)
	}
	for _, name := range names {
		if registry == nil {
			return true
		}
		if tool, ok := registry.Get(name); !ok || tool.Spec().Mutating {
			return true
		}
	}
	return false
}
