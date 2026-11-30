package agent

import (
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

const (
	unparkablePrefix = "Refused: this call cannot be held for the operator's approval ("
	unparkableAdvice = "Call it again with a shorter id, or with arguments that are one JSON object writing each key once."
)

// answerOf is the unframed content of the tool message that answers id, and whether one does.
func answerOf(history []llm.Message, id string) (string, bool) {
	for _, m := range history {
		if m.Role == llm.RoleTool && m.ToolCallID == id {
			return PlainToolOutput(m.Content), true
		}
	}
	return "", false
}

// T4-C1: a gated call whose record would break a CHECK of aura.tool_approvals is refused with a
// result the model can read. It is never parked, which would roll the whole park round back,
// and never dispatched, where the gateway would still raise its own challenge.
func TestUnparkableGatedCallIsRefused(t *testing.T) {
	cases := []struct {
		name, id, args, reason string
	}{
		{name: "tool_call_id", id: strings.Repeat("c", 129), args: gatedDeleteArgs, reason: "the call id is longer than 128 characters"},
		{name: "grant_action", id: "G", args: `{"action":"` + strings.Repeat("à", 129) + `","name":"obsolete-skill"}`, reason: "the action is longer than 128 characters"},
		{name: "execute_args", id: "G", args: `["delete","obsolete-skill"]`, reason: "the arguments are not a JSON object"},
		// Important-1 (Task 14 review): keys equal under encoding/json's case folding decode as one,
		// the last winning, and the record's jsonb reorders them, so the accept would run another call.
		{name: "case-variant keys", id: "G", args: `{"action":"list","Action":"delete","name":"obsolete-skill"}`, reason: `the arguments hold "action" and "Action", which decode as one key`},
		{name: "nested repeat", id: "G", args: `{"action":"delete","name":"obsolete-skill","options":[{"force":true,"FORCE":false}]}`, reason: `the arguments hold "force" and "FORCE", which decode as one key`},
		{name: "exact repeat", id: "G", args: `{"action":"delete","name":"kept","name":"obsolete-skill"}`, reason: `the arguments hold "name" and "name", which decode as one key`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newParkFixture(t, true, callsRound(toolCall(tc.id, "skill_manage", tc.args)))
			// An ask policy names every subject: an unknown action, or arguments no action can
			// be read from, is then gated as well.
			f.gw.SetPolicyStore(askPolicies{})
			evs := f.run(t, personCtx())

			if pauses := pausesIn(evs); len(pauses) != 0 || hasParkedTurn(evs) {
				t.Fatalf("an unparkable call parked: %+v", pauses)
			}
			answer, ok := answerOf(f.agent.HistoryForTest(), tc.id)
			want := unparkablePrefix + tc.reason + "). " + unparkableAdvice
			if !ok || answer != want {
				t.Fatalf("answer = %q (found %v), want %q", answer, ok, want)
			}
			if got := f.log.entries(); len(got) != 0 {
				t.Fatalf("the unparkable call ran: %v", got)
			}
			if end := endOf(t, evs, tc.id); !end.Refused || end.Status != "error" {
				t.Fatalf("the refused call ends %+v, want a refusal with status error", end)
			}
		})
	}
}

// The refusal holds beside a call that does park: that call still gets its card, and the
// unparkable one is answered, not dispatched.
func TestUnparkableCallBesideAParkedOne(t *testing.T) {
	long := strings.Repeat("c", 129)
	f := newParkFixture(t, true, callsRound(
		toolCall(long, "skill_manage", `{"action":"delete","name":"first"}`),
		toolCall("G", "skill_manage", `{"action":"delete","name":"second"}`),
	))
	evs := f.run(t, personCtx())

	if pauses := pausesIn(evs); len(pauses) != 1 || pauses[0].ToolCallID != "G" {
		t.Fatalf("pauses = %+v, want only G's card", pauses)
	}
	if ids := callIDs(parkedTurnIn(t, evs).Calls); !slices.Equal(ids, []string{long, "G"}) {
		t.Fatalf("parked turn calls = %v, want both", ids)
	}
	if answer, _ := answerOf(f.agent.HistoryForTest(), long); !strings.Contains(answer, unparkablePrefix) {
		t.Fatalf("answer = %q, want the refusal", answer)
	}
	if got := f.log.entries(); len(got) != 0 {
		t.Fatalf("a call ran: %v", got)
	}
}
