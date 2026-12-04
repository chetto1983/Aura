package runner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/llm"
)

// schedApprovalPending builds a scheduled_task_approval ask_user pause like the model
// relay (or the removed reminder sweep) created — kind=approval + resume_context carrying the task id.
func schedApprovalPending(taskID string) askuser.Pending {
	rc, _ := json.Marshal(map[string]string{"type": "scheduled_task_approval", "task_id": taskID})
	return askuser.Pending{
		Token:          "tok-1",
		ConversationID: "conv-1",
		Kind:           "approval",
		ToolCallID:     "call-1",
		ResumeContext:  rc,
	}
}

func TestScheduledApprovalTaskID(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		context string
		wantID  string
		wantOK  bool
	}{
		"a scheduled approval":       {`{"type":"scheduled_task_approval","task_id":"019f9349"}`, "019f9349", true},
		"one naming no task":         {`{"type":"scheduled_task_approval","task_id":""}`, "", true},
		"no resume context":          {``, "", false},
		"a malformed resume context": {`{"type":`, "", false},
		// A shell or gateway approval also carries a resume_context: only the type tells them apart.
		"another approval type":  {`{"type":"shell_approval","task_id":"t-1"}`, "", false},
		"a type in another case": {`{"TYPE":"scheduled_task_approval","task_id":"t-1"}`, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			id, ok := ScheduledApprovalTaskID(json.RawMessage(tc.context))
			if id != tc.wantID || ok != tc.wantOK {
				t.Fatalf("ScheduledApprovalTaskID = %q, %v; want %q, %v", id, ok, tc.wantID, tc.wantOK)
			}
		})
	}
}

// Every answer an operator can give a creation card closes it with the upgrade answer, recorded
// as a decline, and needs no resume transaction: it changes no task. A cancel ends the turn on its
// own path (cancelConversation).
func TestAStaleCreationCardClosesWithTheUpgradeAnswer(t *testing.T) {
	for name, resp := range map[string]ResponseInput{
		"an accept":     {Action: askuser.ActionAccept, Content: "yes"},
		"a decline":     {Action: askuser.ActionDecline},
		"a typed reply": {Action: askuser.ActionAccept, Content: "sì, ma alle 9"},
	} {
		t.Run(name, func(t *testing.T) {
			conv, pauses := newFakeConvStore(), newFakePauseStore()
			r := &Runner{resumeCommitter: newSplitResumeCommitter(conv, pauses), pause: pauses, Conv: conv}
			id := newConvID(t)
			token, err := seedApprovalPause(context.Background(), r, id, "Approve?", schedApprovalPending("task-99").ResumeContext, allResumeDecisions())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.SubmitAnswer(context.Background(), token, resp); err != nil {
				t.Fatalf("submit: %v", err)
			}
			answer := pauses.answers[token]
			if answer.Action != askuser.ActionDecline || answer.Content != StaleCreationPauseAnswer {
				t.Fatalf("answer = %+v; want a decline carrying the upgrade answer", answer)
			}
			turns := conv.turns[id]
			if last := turns[len(turns)-1]; last.Role != llm.RoleTool || last.Content != StaleCreationPauseAnswer {
				t.Fatalf("tool turn = %+v; want the upgrade answer", last)
			}
		})
	}
}

func TestAnswerTurn_ApprovalPreservesAnswerAndRequiresResponse(t *testing.T) {
	r := &Runner{}
	p := askuser.Pending{Token: "t", ConversationID: "c", Kind: "approval", ToolCallID: "call-9"}
	turn := r.answerTurn(p, ResponseInput{Action: askuser.ActionAccept, Content: "yes"})
	if !strings.HasPrefix(turn.Content, "yes\n\n") || !strings.Contains(turn.Content, "Always respond to the user") {
		t.Fatalf("approval must preserve the answer and require visible closure, got %q", turn.Content)
	}
}
