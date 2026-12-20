package agent

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
)

// memoryGrants is the durable "always" store, in memory.
type memoryGrants struct {
	mu   sync.Mutex
	rows map[string]bool
}

func (m *memoryGrants) Grant(_ context.Context, identity, tool, action, _, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[identity+"\x00"+tool+"\x00"+action] = true
	return nil
}

func (m *memoryGrants) Has(_ context.Context, identity, tool, action string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rows[identity+"\x00"+tool+"\x00"+action], nil
}

// The shell's card offers "always" for that command; once accepted that way, the same command
// runs with no card, here and with nobody in the run, and another one does not.
func TestAnAlwaysOnAShellCardCoversThatCommandOnly(t *testing.T) {
	f := newShellFixture(t, config.ProfileSingleUserHardened)
	f.gw.SetGrantStore(&memoryGrants{rows: map[string]bool{}})
	f.shell.Standing = f.gw

	evs := runAgent(t, f.agent(nil, nil, callsRound(toolCall("R", "shell_exec", rmBuildArgs))), personCtx())
	pauses := pausesIn(evs)
	if len(pauses) != 1 || pauses[0].Approval == nil || len(pauses[0].Options) != 2 {
		t.Fatalf("pauses = %+v, want one card with once and always", pauses)
	}
	approval := pauses[0].Approval
	if approval.SubjectTool != "shell_exec" || approval.SubjectAction == "" ||
		pauses[0].Options[1].Value != "gateway_scope:always:shell_exec "+approval.SubjectAction {
		t.Fatalf("approval = %+v, options = %+v; want the command as the always subject", approval, pauses[0].Options)
	}

	identity := "11111111-1111-4111-8111-111111111111"
	if got := f.gw.RecordGrant(ownerCtx(), gateway.GrantRequest{
		ConversationID: f.sessionID, IdentityID: identity, OperatorID: identity,
		Tool: approval.SubjectTool, Action: approval.SubjectAction, Scope: gateway.ScopeAlways,
	}); got != gateway.ScopeAlways {
		t.Fatalf("RecordGrant = %q, want always", got)
	}

	again := runAgent(t, f.agent(nil, nil, callsRound(toolCall("R2", "shell_exec", rmBuildArgs))), personCtx())
	if pauses := pausesIn(again); len(pauses) != 0 {
		t.Fatalf("the granted command parked again: %+v", pauses)
	}
	history := []llm.Message{{Role: llm.RoleUser, Content: "nightly cleanup"}}
	runAgent(t, f.agent(history, nil, callsRound(toolCall("R3", "shell_exec", rmBuildArgs))), ownerCtx())
	other := runAgent(t, f.agent(history, nil, callsRound(toolCall("R4", "shell_exec", `{"command":"rm -rf docs"}`))), ownerCtx())

	want := []string{"/workspace: rm -rf build", "/workspace: rm -rf build"}
	if got := f.box.Commands(); !slices.Equal(got, want) {
		t.Fatalf("the box ran %v, want %v", got, want)
	}
	if end := toolEnd(t, other, "R4"); !end.Refused {
		t.Fatalf("R4 = %+v, want another command refused with nobody to ask", end)
	}
}
