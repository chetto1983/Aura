package runner

import (
	"context"
	"fmt"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// closeParkedTurn ends every record of a parked turn that has not run in to, cancelled or
// not_run, and answers its call with that state's text. A pending record closes with its pause,
// through a resume claim, so the D1 trigger sees the record decided first. An accepted record's
// pause is already resumed, so it moves through CommitParkedOutcome. A running record is left to
// the next turn's recovery, which knows whether its result landed.
//
// The pending claim is built from the record, not read back through the pause store, whose lazy
// expiry would hide a pause past its TTL that the sweep has not reached yet.
func (r *Runner) closeParkedTurn(ctx context.Context, convID string, records []toolapprovals.Record, to toolapprovals.Status) error {
	for _, rec := range records {
		text, err := settledText(to, rec.ToolName, rec.Brief)
		if err != nil {
			return err
		}
		turn := conversations.AppendTurnParams{ConversationID: convID, Role: llm.RoleTool, ToolCallID: rec.ToolCallID, Content: text}
		switch rec.Status {
		case toolapprovals.StatusPending:
			err = r.resumeCommitter.CommitResume(ctx, ResumeClaim{
				Token: rec.PauseToken, Answer: askuser.ResumeAnswer{Action: askuser.ActionExpired, Content: text},
				Turn: turn, toolApproval: &toolApprovalDecision{to: to},
			})
		case toolapprovals.StatusAccepted:
			err = r.resumeCommitter.CommitParkedOutcome(ctx, rec.ID, toolapprovals.StatusAccepted, to, turn)
		}
		if err != nil {
			return fmt.Errorf("close parked call %s as %s: %w", rec.ToolCallID, to, err)
		}
	}
	return nil
}
