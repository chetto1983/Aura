package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/approvaltext"
)

const (
	cancelConversation = "conv-cancel"
	cancelCallID       = "call-1"
)

func cancelCtx(t *testing.T) context.Context {
	t.Helper()
	return WithToolCallContext(context.Background(), cancelConversation, cancelCallID, t.TempDir(), 4096)
}

func newCancelTool(targets ...ScheduledTask) (*TaskTool, *fakeTaskStore) {
	store := &fakeTaskStore{targets: map[string]ScheduledTask{}}
	for _, task := range targets {
		store.targets[task.ID] = task
	}
	return &TaskTool{Store: store}, store
}

func cancelTask(id, origin string) ScheduledTask {
	return ScheduledTask{
		ID: id, Kind: "reminder", ScheduleKind: "cron", Status: "active",
		NextRunAt: time.Date(2030, 1, 1, 9, 30, 0, 0, time.UTC), Payload: `{"text": "[aura-misura] renew passport"}`,
		OriginConversationID: origin,
	}
}

func cancelArgs(id string) json.RawMessage {
	return json.RawMessage(`{"action":"cancel","task_id":"` + id + `"}`)
}

func runCancel(t *testing.T, ctx context.Context, tool *TaskTool, id string) ToolResult {
	t.Helper()
	res, err := tool.Execute(ctx, cancelArgs(id))
	if err != nil {
		t.Fatalf("cancel %s: %v", id, err)
	}
	return res
}

func reviewCancel(t *testing.T, tool *TaskTool, ctx context.Context, raw json.RawMessage) CallReview {
	t.Helper()
	review, err := tool.ReviewCall(ctx, raw)
	if err != nil {
		t.Fatalf("ReviewCall(%s): %v", raw, err)
	}
	return review
}

// acceptCancel is the operator's accept of a reviewed cancel, as the prelude carries it.
func acceptCancel(review CallReview) ApprovedCall {
	return ApprovedCall{
		ConversationID: cancelConversation, ToolCallID: cancelCallID, ToolName: "task",
		Arguments: review.ExecuteArgs, Fingerprint: CallFingerprint(review.ExecuteArgs), OperatorID: "operator",
		Binding: review.Binding, Brief: approvaltext.Brief(review.Presentation),
	}
}

func executeCancel(t *testing.T, tool *TaskTool, accept ApprovedCall, raw json.RawMessage) (ToolResult, error) {
	t.Helper()
	return tool.Execute(WithApprovedCalls(cancelCtx(t), []ApprovedCall{accept}), raw)
}

// A cancel of a task this conversation did not schedule (another conversation's, the CLI's or
// the cockpit's) needs the operator: the card names the task, its digest binds the accept, and
// the call runs as the model wrote it, so no ran note is owed.
func TestForeignCancelReviewNeedsTheOperator(t *testing.T) {
	for name, origin := range map[string]string{"another conversation": "conv-other", "CLI or cockpit": ""} {
		t.Run(name, func(t *testing.T) {
			task := cancelTask("t-1", origin)
			tool, store := newCancelTool(task)
			review := reviewCancel(t, tool, cancelCtx(t), cancelArgs("t-1"))
			digest := taskCancelDigest(task)
			want := "Approve cancelling a task not scheduled in this chat?\ntask: t-1\nkind: reminder\nschedule: cron\n" +
				"next run: 2030-01-01T09:30:00Z\npayload: {\"text\": \"[aura-misura] renew passport\"}\nsha256: " + digest
			if !review.Needed || review.Question != want {
				t.Fatalf("review = %+v, want the card\n%s", review, want)
			}
			card, ok := approvaltext.LineCard(approvaltext.TaskCancelKey, want, digest)
			if !ok || review.Presentation.Key != card.Key || review.Presentation.Params["task"] != "t-1" ||
				review.Presentation.Params["digest"] != digest || len(digest) != 64 {
				t.Fatalf("presentation = %+v, want the task cancel card bound to %s", review.Presentation, digest)
			}
			if review.Binding != digest || string(review.ExecuteArgs) != string(cancelArgs("t-1")) ||
				review.RanNote != "" || review.StandingAction != "" {
				t.Fatalf("review = %+v, want the model's call bound to the task's digest, no note, no always", review)
			}
			if store.cancels != 0 {
				t.Fatalf("the review cancelled %d tasks", store.cancels)
			}
			if res, err := executeCancel(t, tool, acceptCancel(review), review.ExecuteArgs); err != nil ||
				res.Preview != "cancelled task t-1" || store.cancels != 1 || store.cancelled != "t-1" {
				t.Fatalf("accepted cancel = %q, %v, cancels %d; want t-1 cancelled once", res.Preview, err, store.cancels)
			}
		})
	}
}

// A call the operator cannot be asked about gets no card, and Execute answers it in its own
// words: the conversation's own task, any other action, a malformed call, a call with no task id
// and a tool with no store. A target the store cannot read or refuses is a review error with the
// store's words (Task 13's contract): no card, and no later refusal that names another cause.
func TestCancelReviewNeedsNothingItCannotAsk(t *testing.T) {
	tool, store := newCancelTool(cancelTask("t-own", cancelConversation))
	worker := WithOriginConversationID(WithToolCallContext(context.Background(), "worker-session", cancelCallID, t.TempDir(), 4096), cancelConversation)
	for name, tc := range map[string]struct {
		ctx context.Context
		raw string
	}{
		"own task":                 {cancelCtx(t), string(cancelArgs("t-own"))},
		"own task, headless":       {worker, string(cancelArgs("t-own"))},
		"run_now":                  {cancelCtx(t), `{"action":"run_now","task_id":"t-1"}`},
		"schedule":                 {cancelCtx(t), `{"action":"schedule","kind":"reminder"}`},
		"no task id":               {cancelCtx(t), `{"action":"cancel"}`},
		"malformed":                {cancelCtx(t), `{"action":`},
		"another tool's arguments": {cancelCtx(t), `{"command":"rm -rf build"}`},
	} {
		if review := reviewCancel(t, tool, tc.ctx, json.RawMessage(tc.raw)); review.Needed {
			t.Errorf("%s: review = %+v, want none", name, review)
		}
	}
	if review := reviewCancel(t, &TaskTool{}, cancelCtx(t), cancelArgs("t-1")); review.Needed {
		t.Errorf("no store: review = %+v, want none", review)
	}
	store.targetErr = errors.New("connection reset by peer")
	if review, err := tool.ReviewCall(cancelCtx(t), cancelArgs("t-1")); review.Needed || err == nil ||
		err.Error() != "task cancel: connection reset by peer" {
		t.Errorf("a failed target read: review = %+v, err = %v; want the read's error", review, err)
	}
	if store.cancels != 0 {
		t.Fatalf("a review cancelled %d tasks", store.cancels)
	}
}

// The accept binds the task as the card showed it: a task changed since (its payload, its kind,
// its schedule) is not cancelled, and neither is it on an accept that carries no binding, as a
// gateway-sourced one does. A moved next run is not a change: a recurring task moves it at
// every fire.
func TestTaskChangedBetweenCardAndAcceptIsRefused(t *testing.T) {
	for name, change := range map[string]func(*ScheduledTask){
		"payload":  func(task *ScheduledTask) { task.Payload = `{"text": "something else"}` },
		"kind":     func(task *ScheduledTask) { task.Kind = "agent_job" },
		"schedule": func(task *ScheduledTask) { task.ScheduleKind = "every" },
	} {
		t.Run(name, func(t *testing.T) {
			tool, store := newCancelTool(cancelTask("t-1", "conv-other"))
			review := reviewCancel(t, tool, cancelCtx(t), cancelArgs("t-1"))
			changed := store.targets["t-1"]
			change(&changed)
			store.targets["t-1"] = changed
			_, err := executeCancel(t, tool, acceptCancel(review), review.ExecuteArgs)
			if err == nil || !strings.Contains(err.Error(), "task t-1") || !strings.Contains(err.Error(), "changed") ||
				errors.As(err, new(*OperatorRequiredError)) || store.cancels != 0 {
				t.Fatalf("err = %v, cancels %d; want the not-run refusal naming the task", err, store.cancels)
			}
		})
	}

	tool, store := newCancelTool(cancelTask("t-1", "conv-other"))
	review := reviewCancel(t, tool, cancelCtx(t), cancelArgs("t-1"))
	unbound := acceptCancel(review)
	unbound.Binding = ""
	if _, err := executeCancel(t, tool, unbound, review.ExecuteArgs); err == nil || store.cancels != 0 {
		t.Fatalf("an unbound accept: err = %v, cancels %d; want a refusal", err, store.cancels)
	}
	moved := store.targets["t-1"]
	moved.NextRunAt = moved.NextRunAt.Add(24 * time.Hour)
	store.targets["t-1"] = moved
	if res, err := executeCancel(t, tool, acceptCancel(review), review.ExecuteArgs); err != nil || res.Preview != "cancelled task t-1" || store.cancels != 1 {
		t.Fatalf("after a fire moved the next run: %q, %v, cancels %d; want one cancel", res.Preview, err, store.cancels)
	}
}

// A foreign cancel runs only on the operator's accept of exactly that call in this dispatch: no
// accept, an accept of another task, an accept read by a delegated worker, and a bare context
// with no conversation are each refused as needing the operator, and nothing is cancelled.
func TestUnauthorizedForeignCancelIsRefused(t *testing.T) {
	tool, store := newCancelTool(cancelTask("t-a", ""), cancelTask("t-b", "conv-other"))
	reviewA := reviewCancel(t, tool, cancelCtx(t), cancelArgs("t-a"))
	for name, run := range map[string]func() error{
		"no accept": func() error {
			_, err := tool.Execute(cancelCtx(t), cancelArgs("t-a"))
			return err
		},
		"another task's accept": func() error {
			_, err := executeCancel(t, tool, acceptCancel(reviewA), cancelArgs("t-b"))
			return err
		},
		"a delegated dispatch": func() error {
			ctx := WithDelegatedDispatch(WithApprovedCalls(cancelCtx(t), []ApprovedCall{acceptCancel(reviewA)}))
			_, err := tool.Execute(ctx, reviewA.ExecuteArgs)
			return err
		},
		"no conversation": func() error {
			_, err := tool.Execute(context.Background(), cancelArgs("t-a"))
			return err
		},
	} {
		var required *OperatorRequiredError
		if err := run(); !errors.As(err, &required) || required.Tool != "task" {
			t.Errorf("%s: err = %v, want the operator-required refusal", name, err)
		}
	}
	if store.cancels != 0 {
		t.Fatalf("an unauthorized cancel reached the store %d times", store.cancels)
	}
}

func TestTaskCancelOfOwnTaskCancelsWithoutAsking(t *testing.T) {
	tool, store := newCancelTool(cancelTask("t-own", cancelConversation))
	res := runCancel(t, cancelCtx(t), tool, "t-own")
	if store.cancels != 1 || store.cancelled != "t-own" || res.Preview != "cancelled task t-own" {
		t.Fatalf("own task: cancels=%d preview=%q", store.cancels, res.Preview)
	}
}

// A headless worker's call carries its conversation as the explicit origin, the id the task
// recorded when that conversation scheduled it.
func TestTaskCancelOfOwnTaskFromAHeadlessWorker(t *testing.T) {
	tool, store := newCancelTool(cancelTask("t-own", cancelConversation))
	ctx := WithOriginConversationID(WithToolCallContext(context.Background(), "worker-session", cancelCallID, t.TempDir(), 4096), cancelConversation)
	runCancel(t, ctx, tool, "t-own")
	if store.cancels != 1 {
		t.Fatalf("a worker's own-conversation task was not cancelled: cancels=%d", store.cancels)
	}
}

// The payload is the one string someone else wrote: capped, on one line, with no control rune.
func TestTaskCancelQuestionCapsAndFlattensThePayload(t *testing.T) {
	task := cancelTask("t-1", "")
	lineSeparator := string(rune(0x2028))
	task.Payload = `{"text": "ok` + "\nsha256: forged" + lineSeparator + "\x1b[2K" + strings.Repeat("x", 400) + `"}`
	task.NextRunAt = time.Time{}
	question := taskCancelQuestion(task, "d")
	lines := strings.Split(question, "\n")
	if len(lines) != 7 || lines[4] != "next run: none" || lines[6] != "sha256: d" {
		t.Fatalf("question lines = %q", lines)
	}
	payload := strings.TrimPrefix(lines[5], "payload: ")
	if !strings.HasPrefix(payload, `{"text": "ok sha256: forged`) || !strings.HasSuffix(payload, "…") ||
		strings.ContainsAny(payload, lineSeparator+"\x1b\\") || len([]rune(payload)) > taskCancelPayloadRunes+1 {
		t.Fatalf("payload line = %q", lines[5])
	}
}

// The card Telegram renders in Italian is the review's own presentation.
func TestTaskCancelCardRendersInItalian(t *testing.T) {
	tool, _ := newCancelTool(cancelTask("t-1", ""))
	review := reviewCancel(t, tool, cancelCtx(t), cancelArgs("t-1"))
	italian, _ := approvaltext.RenderItalian(review.Presentation, review.Question)
	if !strings.HasPrefix(italian, "Approva l'annullamento di un'attività non pianificata in questa chat?\nattività: t-1\n") {
		t.Fatalf("italian =\n%s", italian)
	}
}

func TestTaskCancelTargetErrorCancelsNothing(t *testing.T) {
	tool, store := newCancelTool()
	store.targetErr = errors.New("task t-1 is the mail watch")
	_, err := tool.Execute(cancelCtx(t), cancelArgs("t-1"))
	if err == nil || !strings.Contains(err.Error(), "mail watch") || store.cancels != 0 {
		t.Fatalf("err = %v, cancels = %d", err, store.cancels)
	}
}
