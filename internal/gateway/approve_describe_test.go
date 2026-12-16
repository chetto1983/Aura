package gateway

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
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
