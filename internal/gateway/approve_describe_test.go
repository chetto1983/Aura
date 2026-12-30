package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
)

// countingDescriber is a tools.ApprovalDescriber that counts how often it is asked.
type countingDescriber struct {
	target string
	err    error
	calls  int
}

func (d *countingDescriber) DescribeForApproval(context.Context, json.RawMessage) (string, error) {
	d.calls++
	return d.target, d.err
}

var _ tools.ApprovalDescriber = (*countingDescriber)(nil)

// What a tool says the call acts on reaches the operator on the card, through approvalLine,
// and never changes the question (spec 2026-10-12). A tool that describes nothing leaves the
// card without a target.
func TestDescribedTargetIsOneLineOnTheCard(t *testing.T) {
	t.Parallel()
	const question = "Approve skill_manage (risk=destructive)?\nThis mutating action is WITHHELD until you accept.\nargs: action: delete\nname: x"
	tests := []struct {
		name, label, want string
	}{
		{"described", "Fattura dell’Enel “urgente”\n<b>· Fatto", "Fattura dell’Enel “urgente” b· Fatto"},
		{"not described", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g, _, ctx := approvedGateway()
			r, err := g.Review(ctx, gatedSpec(), gatedArgs(), testKey(), &countingDescriber{target: tt.label})
			if err != nil || !r.Needed {
				t.Fatalf("Review = %+v, %v; want a card", r, err)
			}
			if r.Question != question {
				t.Fatalf("question = %q, want it unchanged: %q", r.Question, question)
			}
			if got, ok := r.Presentation.Params["target"]; got != tt.want || ok != (tt.want != "") {
				t.Fatalf("target = %q (present %v), want %q", got, ok, tt.want)
			}
		})
	}
}

// Once the tool named what the call acts on, no surface shows the call's id (operator, 2026-12-27).
// Every other argument stays, and so does an id the name may not stand for: one of several keys that
// read as "id", one in another case, one that is not a string, one with no name in its place.
func TestTheCardOfANamedTargetHidesItsID(t *testing.T) {
	t.Parallel()
	const name = "trattativa «Impianto»"
	const secret = `{"type":"object","properties":{"id":{"type":"string","writeOnly":true}}}`
	tests := []struct {
		name, target, schema, args, want string
	}{
		{"the id alone", name, "", `{"id":"01opp"}`, ""},
		{"beside others", name, "", `{"action":"delete","id":"01opp","company_id":"01co"}`, "action: delete\ncompany_id: 01co"},
		{"an escaped key", name, "", `{"\u0069d":"01opp","force":true}`, "force: true"},
		{"a nested id stays", name, "", `{"id":"01opp","row":{"id":"01row"}}`, `row: {"id":"01row"}`},
		{"a secret id", name, secret, `{"id":"01opp"}`, ""},
		{"no named target", "", "", `{"id":"01opp"}`, "id: 01opp"},
		{"a target that shows nothing", "\u200b<>", "", `{"id":"01opp"}`, "id: 01opp"},
		{"a secret id with no target", "", secret, `{"id":"01opp"}`, "id: ••••"},
		{"a number", name, "", `{"id":7}`, "id: 7"},
		{"an object", name, "", `{"id":{"all":true}}`, `id: {"all":true}`},
		{"a list", name, "", `{"id":["01opp","01b"]}`, "id: 01opp, 01b"},
		{"a repeated id", name, "", `{"id":"01opp","id":"01b"}`, "id: 01opp\nid: 01b"},
		{"an id in another case beside it", name, "", `{"id":"01opp","ID":"01b"}`, "id: 01opp\nID: 01b"},
		{"a key that reads as id beside it", name, "", `{"<id>":"01b","id":"01opp"}`, "id: 01b\nid: 01opp"},
		{"an id in another case alone", name, "", `{"Id":"01opp"}`, "Id: 01opp"},
		{"no arguments", name, "", `{}`, "(none)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g, _, ctx := approvedGateway()
			r, err := g.Review(ctx, mailSpec(tt.schema), json.RawMessage(tt.args), testKey(), &countingDescriber{target: tt.target})
			if err != nil || !r.Needed || !approvaltext.Valid(r.Presentation) {
				t.Fatalf("Review = %+v, %v; want a valid card", r, err)
			}
			if got := r.Presentation.Params["args"]; got != tt.want || r.Presentation.Params["omitted"]+r.Presentation.Params["omitted_args"] != "" {
				t.Fatalf("params = %+v, want args %q and nothing counted as cut", r.Presentation.Params, tt.want)
			}
			question := "Approve mail__send_message (risk=destructive)?\nThis mutating action is WITHHELD until you accept."
			if tt.want != "" {
				question += "\nargs: " + tt.want
			}
			if r.Question != question {
				t.Fatalf("question = %q, want %q", r.Question, question)
			}
			italian, whole := approvaltext.RenderItalian(r.Presentation, "fallback")
			if !whole || strings.Contains(italian, "argomenti:") != (tt.want != "") || strings.HasSuffix(italian, "\noggetto: "+name) != (tt.target == name) {
				t.Fatalf("Telegram = %q", italian)
			}
		})
	}
}
