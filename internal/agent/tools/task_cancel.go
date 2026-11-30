package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/approvaltext"
)

// A cancel stops a task for good, and the gateway lets it through at Normal tier. So the
// model cancels at once only a task its own conversation scheduled; any other one — from
// another conversation, the CLI or the cockpit — is parked behind the operator's card and runs
// only on their accept of that task as the card showed it
// (docs/superpowers/specs/2026-11-26-task-cancel-foreign-approval-design.md).

const taskCancelPayloadRunes = 160

// ReviewCall parks a cancel of a task this conversation did not schedule, read from the call's
// own context (AM-4). The accept runs the model's call as written, bound to the task's digest:
// Execute refuses it once the task has changed. Another action, a malformed call, a call with no
// task id and the conversation's own task need no card, and Execute answers them in its own words.
// A target the store cannot read or refuses is a review error, its words refusing the call before
// the operator is asked, as pack_review's are: a read that fails here and succeeds at Execute
// would otherwise be refused there for a cause that is not the real one.
func (t *TaskTool) ReviewCall(ctx context.Context, raw json.RawMessage) (CallReview, error) {
	var a taskArgs
	if t.Store == nil || json.Unmarshal(raw, &a) != nil || a.Action != "cancel" || strings.TrimSpace(a.TaskID) == "" {
		return CallReview{}, nil
	}
	task, own, err := t.cancelTarget(ctx, raw)
	if err != nil || own {
		return CallReview{}, err
	}
	digest := taskCancelDigest(task)
	question := taskCancelQuestion(task, digest)
	card, ok := approvaltext.LineCard(approvaltext.TaskCancelKey, question, digest)
	if !ok {
		return CallReview{}, fmt.Errorf("task cancel: the approval card for task %s cannot be shown, so it was not run", task.ID)
	}
	return CallReview{
		Needed: true, Question: question, Presentation: card,
		ExecuteArgs: append(json.RawMessage(nil), raw...), Binding: digest,
	}, nil
}

func (t *TaskTool) actionCancel(ctx context.Context, raw json.RawMessage) (ToolResult, error) {
	task, own, err := t.cancelTarget(ctx, raw)
	if err != nil {
		return ToolResult{}, err
	}
	if !own {
		if err := requireCancelAccept(ctx, raw, task); err != nil {
			return ToolResult{}, err
		}
	}
	if err := t.Store.CancelScheduledTask(ctx, task.ID); err != nil {
		return ToolResult{}, fmt.Errorf("task cancel: %w", err)
	}
	s := "cancelled task " + task.ID
	return ToolResult{Preview: s, Bytes: len(s)}, nil
}

// cancelTarget reads the task a cancel would stop, as both the review and Execute see it, and
// whether the calling conversation scheduled it. An originless task is never its own: empty
// never equals empty.
func (t *TaskTool) cancelTarget(ctx context.Context, raw json.RawMessage) (ScheduledTask, bool, error) {
	id, err := requireTaskID(ctx, raw, "cancel")
	if err != nil {
		return ScheduledTask{}, false, err
	}
	task, err := t.Store.CancelTarget(ctx, id)
	if err != nil {
		return ScheduledTask{}, false, fmt.Errorf("task cancel: %w", err)
	}
	return task, task.OriginConversationID != "" && task.OriginConversationID == callerConversationID(ctx), nil
}

// requireCancelAccept lets a foreign cancel run only on the operator's accept of exactly this
// call, and only while the task is the one its card showed. An accept with no binding (one the
// gateway sourced) binds nothing, so it cancels nothing either.
func requireCancelAccept(ctx context.Context, raw json.RawMessage, task ScheduledTask) error {
	if err := RequireApproval(ctx, "task", raw, "cancel "+task.ID); err != nil {
		return err
	}
	if call, _ := ApprovedCallFor(ctx); call.Binding != taskCancelDigest(task) {
		return notRunError(fmt.Sprintf("The cancel of task %s was approved, but the task changed since the operator saw it: "+
			"it was not run. Call it again if it is still needed.", task.ID))
	}
	return nil
}

// taskCancelDigest binds the approval to the task and what it does. The next fire is left out:
// a recurring task moves it at every run, and an approval must survive the operator's pause.
func taskCancelDigest(task ScheduledTask) string {
	return approvalDigest("task_cancel", task.ID, task.Kind, task.ScheduleKind, task.Payload)
}

// taskCancelQuestion is the approval card, one value per line. The payload is the only text
// someone else wrote: flatText keeps it on one line, so it cannot forge a line of the card.
func taskCancelQuestion(task ScheduledTask, digest string) string {
	next := "none"
	if !task.NextRunAt.IsZero() {
		next = task.NextRunAt.UTC().Format(time.RFC3339)
	}
	return strings.Join([]string{
		"Approve cancelling a task not scheduled in this chat?",
		"task: " + task.ID,
		"kind: " + task.Kind,
		"schedule: " + task.ScheduleKind,
		"next run: " + next,
		"payload: " + flatText(task.Payload, taskCancelPayloadRunes),
		"sha256: " + digest,
	}, "\n")
}

// callerConversationID is the conversation a call belongs to: a headless worker's explicit
// origin, else the tool-call session. It is the id a scheduled task records as its origin.
func callerConversationID(ctx context.Context) string {
	if id := OriginConversationIDFromContext(ctx); id != "" {
		return id
	}
	return SessionIDFromContext(ctx)
}
