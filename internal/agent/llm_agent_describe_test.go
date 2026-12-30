package agent

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
)

const reviewRefusalPrefix = "Refused before the operator was asked: "

// A describer's refusal is the review's error, and the park round refuses the call with it
// (ruling T8-Q1): the model reads the board's own words and the tool never runs. The dispatch
// carries no describer, so this is the only place the refusal can reach the model.
func TestDescriberRefusalReachesTheModel(t *testing.T) {
	const refusal = "card c1 is not on the board you listed: run board list or board search first"
	f := newParkFixture(t, true, callsRound(toolCall("G", "skill_manage", gatedDeleteArgs)))
	f.gated.describeErr = errors.New(refusal)
	evs := f.run(t, personCtx())

	if pauses := pausesIn(evs); len(pauses) != 0 || hasParkedTurn(evs) {
		t.Fatalf("a refused call parked: %+v", pauses)
	}
	if answer, ok := answerOf(f.agent.HistoryForTest(), "G"); !ok || answer != reviewRefusalPrefix+refusal {
		t.Fatalf("answer = %q (found %v), want the describer's refusal", answer, ok)
	}
	if got := f.log.entries(); len(got) != 0 {
		t.Fatalf("the refused call ran: %v", got)
	}
}

// A call whose card no surface could render is refused with that reason, instead of being
// sent to a dispatch that would deny it for not being parked.
func TestInvalidCardCallIsRefusedWithItsReason(t *testing.T) {
	long := strings.Repeat("t", 300)
	f := newParkFixture(t, true, callsRound(toolCall("G", long, gatedDeleteArgs)))
	spec := fixtureSpec(long, true)
	spec.Destructive = true
	f.agent.registry.Register(&parkTool{spec: spec, log: f.log})
	evs := f.run(t, personCtx())

	if pauses := pausesIn(evs); len(pauses) != 0 || hasParkedTurn(evs) {
		t.Fatalf("a call with an invalid card parked: %+v", pauses)
	}
	want := reviewRefusalPrefix + "gateway: the approval card for this call is not valid"
	if answer, ok := answerOf(f.agent.HistoryForTest(), "G"); !ok || answer != want {
		t.Fatalf("answer = %q (found %v), want %q", answer, ok, want)
	}
	if end := endOf(t, evs, "G"); !end.Refused || end.Status != "error" {
		t.Fatalf("the refused call ends %+v, want a refusal with status error", end)
	}
	if got := f.log.entries(); len(got) != 0 {
		t.Fatalf("the refused call ran: %v", got)
	}
}

// The card names the target in place of the call's id, and the call that is stored, pinned and later
// run still carries it: two records of one name show one text and never share an approval.
func TestTheParkedCallKeepsTheIDItsCardDoesNotShow(t *testing.T) {
	const first, second = `{"action":"delete","id":"01first"}`, `{"action":"delete","id":"01second"}`
	f := newParkFixture(t, true, callsRound(toolCall("G1", "skill_manage", first), toolCall("G2", "skill_manage", second)))
	pauses := pausesIn(f.run(t, personCtx()))
	if len(pauses) != 2 {
		t.Fatalf("pauses = %+v, want a card for each record", pauses)
	}
	for i, args := range []string{first, second} {
		parked := pauses[i].Approval
		if string(parked.ExecuteArgs) != args || parked.Fingerprint != tools.CallFingerprint(json.RawMessage(args)) {
			t.Fatalf("parked %s with fingerprint %q, want the whole call %s", parked.ExecuteArgs, parked.Fingerprint, args)
		}
		if params := parked.Presentation.Params; params["args"] != "action: delete" || params["target"] != "Skill obsoleta" || strings.Contains(pauses[i].Question, "01") {
			t.Fatalf("card = %+v, question %q; want the target and no id", params, pauses[i].Question)
		}
	}
	if pauses[0].Approval.Fingerprint == pauses[1].Approval.Fingerprint {
		t.Fatal("two records share one fingerprint")
	}
}

var _ tools.ApprovalDescriber = (*parkTool)(nil)
