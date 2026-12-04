package runner

import (
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
)

func TestClassifyResolve(t *testing.T) {
	ordinary := askuser.Pending{Kind: "clarification"}
	gateway := askuser.Pending{Kind: tools.KindApproval} // shell/gateway approval: no scheduled resume ctx
	sched := schedApprovalPending("11112222-3333-4444-5555-666677778888")

	cases := []struct {
		name      string
		pending   askuser.Pending
		action    string
		remaining int
		want      ResolveDirective
	}{
		{"cancel wins", sched, askuser.ActionCancel, 0, ResolveDirective{OutcomeTerminated, 0}},
		{"remaining wins over continue", ordinary, askuser.ActionAccept, 2, ResolveDirective{OutcomePending, 2}},
		{"sched accept -> acknowledgement", sched, askuser.ActionAccept, 0, ResolveDirective{OutcomeContinue, 0}},
		{"sched decline -> acknowledgement", sched, askuser.ActionDecline, 0, ResolveDirective{OutcomeContinue, 0}},
		{"ordinary accept -> continue", ordinary, askuser.ActionAccept, 0, ResolveDirective{OutcomeContinue, 0}},
		{"gateway approval -> continue", gateway, askuser.ActionAccept, 0, ResolveDirective{OutcomeContinue, 0}},
		{"sched with remaining still pending", sched, askuser.ActionAccept, 1, ResolveDirective{OutcomePending, 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := classifyResolve(c.pending, c.action, c.remaining); got != c.want {
				t.Fatalf("classifyResolve = %+v, want %+v", got, c.want)
			}
		})
	}
}
