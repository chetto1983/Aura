package tools

import (
	"encoding/json"
	"strings"
	"testing"
)

// A multiplexed tool whose schema offers no action (swarm_spawn) is declared by name alone. A
// classifier that does not bind it drops it before any action is demanded; with no classifier
// wired every entry is kept, so the action check still fails closed.
func TestAMultiplexedToolWithNoActionEnumIsDroppedBeforeItsActionIsChecked(t *testing.T) {
	t.Parallel()
	tool, _, _ := consentTool()
	tool.Tools.Register(manifestTool{spec: Spec{Name: "swarm_spawn", Mutating: true, Multiplexed: true,
		Parameters: json.RawMessage(`{"type":"object"}`)}})
	declared := []declaredTool{{Tool: "swarm_spawn"}}

	tool.DestructiveSubject = func(Spec, string) bool { return false }
	subjects, err := tool.declaredSubjects(declared)
	if err != nil || len(subjects) != 0 {
		t.Fatalf("declaredSubjects = %+v, %v; want swarm_spawn dropped with no error", subjects, err)
	}

	tool.DestructiveSubject = nil
	if _, err := tool.declaredSubjects(declared); err == nil || !strings.Contains(err.Error(), "needs one of its actions") {
		t.Fatalf("with no classifier the entry must be kept and refused, got %v", err)
	}
}
