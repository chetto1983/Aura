package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/llm"
)

const unparkablePrefix = "Refused: this call cannot be held for the operator's approval ("

// jsonEscape is the JSON escape \u<hex>, spelled out so no editor turns it into its rune.
func jsonEscape(hex string) string { return string(rune(92)) + "u" + hex }

// refusalText is the whole answer to an unparkable call: the reason, then only the advice that
// fits it.
func refusalText(reason, advice string) string { return unparkablePrefix + reason + "). " + advice }

func caseRefusal(earlier, later string) string {
	return refusalText(`the arguments hold the keys "`+earlier+`" and "`+later+`", which differ only in letter case `+
		`and count as one key, even inside a map`, "Call it again and keep one of the two keys and drop the other.")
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
		name, id, args, want string
	}{
		{name: "tool_call_id", id: strings.Repeat("c", 129), args: gatedDeleteArgs,
			want: refusalText("the call id is longer than 128 characters", "Call it again with a shorter id.")},
		{name: "grant_action", id: "G", args: `{"action":"` + strings.Repeat("à", 129) + `","name":"obsolete-skill"}`,
			want: refusalText("the action is longer than 128 characters", "Call it again with a shorter action.")},
		{name: "execute_args", id: "G", args: `["delete","obsolete-skill"]`,
			want: refusalText("the arguments are not a JSON object", "Call it again with arguments that are one JSON object.")},
		// Important-1 (Task 14 review): keys equal under encoding/json's case folding decode as one,
		// the last winning, and the record's jsonb reorders them, so the accept would run another call.
		{name: "case-variant keys", id: "G", args: `{"action":"list","Action":"delete","name":"obsolete-skill"}`, want: caseRefusal("action", "Action")},
		{name: "nested repeat", id: "G", args: `{"action":"delete","name":"obsolete-skill","options":[{"force":true,"FORCE":false}]}`, want: caseRefusal("force", "FORCE")},
		{name: "exact repeat", id: "G", args: `{"action":"delete","name":"kept","name":"obsolete-skill"}`,
			want: refusalText(`the arguments hold the key "name" written twice`, "Call it again and write the key once.")},
		// Re-review 1: a number no float64 holds, between the two keys, stopped the first scan there.
		{name: "overflow between keys", id: "G", args: `{"action":"create","pad":1e400,"Action":"delete","name":"obsolete-skill"}`, want: caseRefusal("action", "Action")},
		// jsonb refuses these, so the record's insert would roll the whole park round back.
		{name: "NUL escape", id: "G", args: `{"action":"delete","name":"obsolete` + jsonEscape("0000") + `skill"}`,
			want: refusalText("the arguments hold a "+jsonEscape("0000")+" escape, which cannot be stored", "Call it again and leave that escape out.")},
		{name: "lone surrogate", id: "G", args: `{"action":"delete","name":"obsolete` + jsonEscape("d800") + `"}`,
			want: refusalText("the arguments hold a UTF-16 surrogate that is not half of a pair, which cannot be stored",
				"Call it again and write the character itself, or both halves of its surrogate pair.")},
		{name: "not UTF-8", id: "G", args: "{\"action\":\"delete\",\"name\":\"obsolete\xff\"}",
			want: refusalText("the arguments hold bytes that are not UTF-8, which cannot be stored", "Call it again and send the text as UTF-8.")},
		// Re-review 2, Minor N1: numeric holds at most 131072 digits before the point (Postgres 18.6).
		{name: "number out of numeric range", id: "G", args: `{"action":"delete","name":"obsolete-skill","n":1e131072}`,
			want: refusalText("the arguments hold a number with more than 131072 digits before the decimal point or 16383 after it, which cannot be stored",
				"Call it again and write the number with fewer digits, or as a string.")},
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
			if !ok || answer != tc.want {
				t.Fatalf("answer = %q (found %v), want %q", answer, ok, tc.want)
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
	reason, advice := unparkableReason("S", json.RawMessage(`{"command":"rm -rf build","env":{"Path":"a","PATH":"b"}}`), "")
	if got := refusalText(reason, advice); got != caseRefusal("Path", "PATH") {
		t.Fatalf("refusal = %q, want %q", got, caseRefusal("Path", "PATH"))
	}
}

// Re-review 2: each reason carries only the advice that fits it, so a refusal over stored text
// never tells the model to shorten its id.
func TestUnparkableAdviceFitsItsReason(t *testing.T) {
	for _, tc := range []struct{ id, args, action, advice string }{
		{"", `{}`, "", "Call it again with an id."},
		{"S", `{"a":"` + jsonEscape("0000") + `"}`, "", "Call it again and leave that escape out."},
		{"S", `{"a":[[1e-16384]]}`, "", "Call it again and write the number with fewer digits, or as a string."},
	} {
		reason, advice := unparkableReason(tc.id, json.RawMessage(tc.args), tc.action)
		if reason == "" || advice != tc.advice {
			t.Errorf("unparkableReason(%q, %s) = %q, %q; want the advice %q", tc.id, tc.args, reason, advice, tc.advice)
		}
	}
	if reason, advice := unparkableReason("S", json.RawMessage(`{"a":1e131071}`), "delete"); reason != "" || advice != "" {
		t.Errorf("a storable call = %q, %q; want it parked", reason, advice)
	}
}
