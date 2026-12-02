package handlers

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
)

// AD-M8: a scheduled job has nobody to ask, so a call its consent does not list is refused, even
// a gated one its owner granted "always": since the consent (spec 2026-12-01) a run calls only
// what its task's card listed. It never pauses, so the handler never auto-rejects a pause or
// rebuilds an ask_user turn, and the run fails naming the refusal.
func TestAgentJobCallOutsideItsConsentIsRefusedNotParked(t *testing.T) {
	t.Parallel()
	store := &ledgerStore{}
	skill := &scheduledMutationTool{}
	registry := tools.NewRegistry()
	registry.Register(skill)
	fc := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("g1", "skill_manage", `{"action":"delete","name":"obsolete-skill"}`)),
		agenttest.ToolCallTurn(agenttest.MakeToolCall("final", "text_response", `{"text":"Nobody could approve the delete."}`)),
	)
	g := gateway.New(config.ProfileSingleUserHardened, store)
	g.SetGrantStore(alwaysGrants{identity: identityctx.LocalOperatorIdentity, tool: "skill_manage", action: "delete"})
	handler := AgentJobHandler{Deps: AgentDeps{Client: fc, Registry: registry, Gateway: g, Consents: approved()}}
	summary, err := handler.Run(identityctx.WithIdentityID(context.Background(), identityctx.LocalOperatorIdentity), Job{
		Payload: []byte(`{"goal":"remove the obsolete skill"}`), StepBudget: 10,
		RunID: "run-gated", OriginConversationID: "11111111-1111-1111-1111-111111111111",
	})
	if _, ok := errors.AsType[refusedCallsError](err); !ok {
		t.Fatalf("Run err = %v, want the run failed on its refusal", err)
	}

	if strings.Contains(summary, autoRejectMarker) || skill.effects != 0 {
		t.Fatalf("summary %q, effects %d; want no auto-rejected pause and no run", summary, skill.effects)
	}
	var refused bool
	for _, m := range fc.LastRequest().Messages {
		if m.Role == llm.RoleTool && m.ToolCallID == "g1" && strings.Contains(m.Content, "not in this scheduled task's consent") {
			refused = true
		}
		for _, call := range m.ToolCalls {
			if call.Function.Name == "ask_user" {
				t.Fatalf("the job's history gained a rebuilt ask_user call: %+v", m)
			}
		}
	}
	if !refused {
		t.Fatal("the model never read the consent refusal")
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.rows) != 1 || store.rows[0].Meta["reason"] != gateway.RefusalOutsideConsent {
		t.Fatalf("ledger rows = %+v, want one outside_consent deny fact", store.rows)
	}
}

// alwaysGrants holds one standing grant, for one identity.
type alwaysGrants struct{ identity, tool, action string }

func (alwaysGrants) Grant(context.Context, string, string, string, string) error { return nil }

func (a alwaysGrants) Has(_ context.Context, identity, tool, action string) (bool, error) {
	return identity == a.identity && tool == a.tool && action == a.action, nil
}

// The operator's card is the answer for every run: a gated call the consent lists runs with
// nobody there and no standing grant.
func TestAgentJobRunsAGatedCallItsConsentLists(t *testing.T) {
	t.Parallel()
	store := &ledgerStore{}
	skill := &scheduledMutationTool{}
	registry := tools.NewRegistry()
	registry.Register(skill)
	fc := agenttest.NewFakeClient(
		agenttest.ToolCallTurn(agenttest.MakeToolCall("g1", "skill_manage", `{"action":"delete","name":"obsolete-skill"}`)),
		agenttest.ToolCallTurn(agenttest.MakeToolCall("final", "text_response", `{"text":"Deleted."}`)),
	)
	handler := AgentJobHandler{Deps: AgentDeps{Client: fc, Registry: registry,
		Gateway:  gateway.New(config.ProfileSingleUserHardened, store),
		Consents: approved(consent.Subject{Tool: "skill_manage", Action: "delete"})}}

	if _, err := handler.Run(identityctx.WithIdentityID(context.Background(), identityctx.LocalOperatorIdentity), Job{
		Payload: []byte(`{"goal":"remove the obsolete skill"}`), StepBudget: 10,
		RunID: "run-granted", OriginConversationID: "11111111-1111-1111-1111-111111111111",
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if skill.effects != 1 {
		t.Fatalf("effects = %d, want the listed call to run once", skill.effects)
	}
}
