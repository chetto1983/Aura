package runner

import (
	"context"
	"encoding/json"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
)

// StaleCreationPauseAnswer closes the creation pause of an agent_job 0166 cancelled. The model
// reads it in the conversation the task was asked for in.
const StaleCreationPauseAnswer = "This task was cancelled when Aura was upgraded: an agent_job is now scheduled from its consent card. Ask the operator whether to schedule it again."

// ScheduledApprovalTaskID reports whether a resume context is a scheduled_task_approval pause's,
// and the task it names ("" when it names none).
func ScheduledApprovalTaskID(resumeContext json.RawMessage) (string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(resumeContext, &fields) != nil || approvaltext.RootString(fields, "type") != "scheduled_task_approval" {
		return "", false
	}
	return approvaltext.RootString(fields, "task_id"), true
}

// operatorResumeClaim is the claim of an operator's answer. A scheduled_task_approval pause is an
// agent_job's creation card from before the consent card: whatever the answer, it closes with
// StaleCreationPauseAnswer and changes no task.
func (r *Runner) operatorResumeClaim(ctx context.Context, token string, pending askuser.Pending, resp ResponseInput) (ResumeClaim, error) {
	if _, stale := ScheduledApprovalTaskID(pending.ResumeContext); stale {
		return r.closingClaim(token, pending, StaleCreationPauseAnswer), nil
	}
	claim := r.resumeClaim(token, pending, resp)
	if err := r.answerFromRecord(ctx, &claim, pending, resp); err != nil {
		return ResumeClaim{}, err
	}
	return claim, askuser.ValidateResumeAnswer(claim.Answer)
}

// closingClaim closes pending with answer, the exact text the model reads, recorded as a decline:
// the task the pause names does not run on it.
func (r *Runner) closingClaim(token string, pending askuser.Pending, answer string) ResumeClaim {
	claim := r.resumeClaim(token, pending, ResponseInput{Action: askuser.ActionDecline, Content: answer})
	claim.Turn.Content, claim.Answer.Content = answer, answer
	return claim
}
