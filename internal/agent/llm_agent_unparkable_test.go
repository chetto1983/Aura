package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

const (
	unparkablePrefix = "Refused: this call cannot be held for the operator's approval ("
	unparkableAdvice = "Call it again with a shorter id, or with arguments that are one JSON object writing each key once."
)

// jsonEscape is the JSON escape \u<hex>, spelled out so no editor turns it into its rune.
func jsonEscape(hex string) string { return string(rune(92)) + "u" + hex }

func caseReason(earlier, later string) string {
	return `the arguments write "` + earlier + `" and "` + later + `", which differ only in letter case and count as one key, ` +
		`even inside a map: keep one and drop the other`
}

func unstorableReason(what string) string {
	return "the arguments hold " + what + ", which cannot be stored: write the text without it"
}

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
		{name: "case-variant keys", id: "G", args: `{"action":"list","Action":"delete","name":"obsolete-skill"}`, reason: caseReason("action", "Action")},
		{name: "nested repeat", id: "G", args: `{"action":"delete","name":"obsolete-skill","options":[{"force":true,"FORCE":false}]}`, reason: caseReason("force", "FORCE")},
		{name: "exact repeat", id: "G", args: `{"action":"delete","name":"kept","name":"obsolete-skill"}`, reason: `the arguments write the key "name" twice: keep one and drop the other`},
		// Re-review 1: a number no float64 holds, between the two keys, stopped the first scan there.
		{name: "overflow between keys", id: "G", args: `{"action":"create","pad":1e400,"Action":"delete","name":"obsolete-skill"}`, reason: caseReason("action", "Action")},
		// jsonb refuses these, so the record's insert would roll the whole park round back.
		{name: "NUL escape", id: "G", args: `{"action":"delete","name":"obsolete` + jsonEscape("0000") + `skill"}`, reason: unstorableReason(`a ` + jsonEscape("0000") + ` escape`)},
		{name: "lone surrogate", id: "G", args: `{"action":"delete","name":"obsolete` + jsonEscape("d800") + `"}`, reason: unstorableReason("a UTF-16 surrogate that is not half of a pair")},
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

// A number no float64 holds is no reason to refuse: with no repeated key the call parks, its
// arguments stored as written.
func TestAnOverflowingNumberAloneStillParks(t *testing.T) {
	args := `{"action":"delete","name":"obsolete-skill","n":1e400}`
	f := newParkFixture(t, true, callsRound(toolCall("G", "skill_manage", args)))
	evs := f.run(t, personCtx())
	if pauses := pausesIn(evs); len(pauses) != 1 || pauses[0].Approval == nil || string(pauses[0].Approval.ExecuteArgs) != args {
		t.Fatalf("pauses = %+v, want G parked with its arguments as written", pauses)
	}
}

// Minor-A (re-review 1): the guard has no schema, so a map's keys that differ only by case (a
// shell environment's Path and PATH, which Go keeps apart) are refused too, and the reason tells
// the model to drop one of them.
func TestCaseVariantKeysOfAMapAreRefusedWithAWayOut(t *testing.T) {
	reason := unparkableReason("S", json.RawMessage(`{"command":"rm -rf build","env":{"Path":"a","PATH":"b"}}`), "")
	if reason != caseReason("Path", "PATH") {
		t.Fatalf("reason = %q, want %q", reason, caseReason("Path", "PATH"))
	}
}
