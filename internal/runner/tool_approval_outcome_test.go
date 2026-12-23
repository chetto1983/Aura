package runner

import (
	"context"
	"testing"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// outcomeSpy is the committer that keeps the move and the outcome it was asked to commit.
type outcomeSpy struct {
	*openCommitter
	to     toolapprovals.Status
	result toolapprovals.CallResult
}

func (s *outcomeSpy) CommitParkedOutcome(_ context.Context, _ string, _, to toolapprovals.Status, result toolapprovals.CallResult, _ conversations.AppendTurnParams) error {
	s.to, s.result = to, result
	return nil
}

// Only a call that ran to done can have failed, and one that may have acted ends unknown: a refused
// or held call that carries an error text, or one that never started, ends not_run and never failed,
// which the record's CHECK would refuse and the store would read as another writer's move.
func TestOnlyACallThatRanCanFail(t *testing.T) {
	h := newOpenHarness(t)
	spy := &outcomeSpy{openCommitter: h.r.resumeCommitter.(*openCommitter)}
	h.r.resumeCommitter = spy
	turn := conversations.AppendTurnParams{ConversationID: h.convID, ToolCallID: "G"}
	for name, tc := range map[string]struct {
		started, notRun bool
		result          toolapprovals.CallResult
		to              toolapprovals.Status
		want            toolapprovals.CallResult
	}{
		"ran, the tool failed":    {true, false, toolapprovals.CallFailed, toolapprovals.StatusDone, toolapprovals.CallFailed},
		"ran clean":               {true, false, toolapprovals.CallSucceeded, toolapprovals.StatusDone, toolapprovals.CallSucceeded},
		"ran, nothing confirmed":  {true, false, toolapprovals.CallUnknown, toolapprovals.StatusUnknown, toolapprovals.CallUnknown},
		"refused with an error":   {true, true, toolapprovals.CallFailed, toolapprovals.StatusNotRun, toolapprovals.CallSucceeded},
		"never started, an error": {false, false, toolapprovals.CallFailed, toolapprovals.StatusNotRun, toolapprovals.CallSucceeded},
		"held, never started":     {false, true, toolapprovals.CallFailed, toolapprovals.StatusNotRun, toolapprovals.CallSucceeded},
	} {
		t.Run(name, func(t *testing.T) {
			call := persistedCall{recordID: "r", started: tc.started}
			if err := h.r.settleApprovedCall(ownedCtx(), call, turn, tc.notRun, tc.result); err != nil {
				t.Fatal(err)
			}
			if spy.to != tc.to || spy.result != tc.want {
				t.Fatalf("committed %s, failed %v; want %s, failed %v", spy.to, spy.result, tc.to, tc.want)
			}
		})
	}
}
