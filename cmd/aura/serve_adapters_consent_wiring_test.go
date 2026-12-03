package main

import (
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
)

// The task tool is wired to the gateway's tier (gateway.DeclaredBound), so an agent_job's card
// lists only the calls a run's consent binds. Losing the wiring would keep every declared entry.
func TestTheTaskToolDropsANonDestructiveDeclaration(t *testing.T) {
	t.Parallel()
	tool := newTaskTool(newCronTaskStore(nil, nil), nil, "UTC", tools.NewRegistry(), nil)
	if tool.DestructiveSubject == nil {
		t.Fatal("the task tool has no destructive classifier: every declared entry would be kept")
	}
	send := tools.Spec{Name: "calendar__send_email", MCPServer: "calendar", Mutating: true, Destructive: true,
		TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: "send_email"}
	read := tools.Spec{Name: "web_fetch"}
	swarm := tools.Spec{Name: "swarm_spawn", Mutating: true, Multiplexed: true}
	if !tool.DestructiveSubject(send, "") {
		t.Error("a destructive send was dropped from the declaration")
	}
	for _, spec := range []tools.Spec{read, swarm} {
		if tool.DestructiveSubject(spec, "") {
			t.Errorf("%s is not destructive but was kept", spec.Name)
		}
	}
}
