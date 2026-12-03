package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
)

type fakeUpgradeIdentities struct{ owners []identity.Identity }

func (f fakeUpgradeIdentities) ListIdentities(context.Context) ([]identity.Identity, error) {
	return f.owners, nil
}

// fakeUpgradePauses holds each owner's open pauses; closing one removes it, as a resume does.
type fakeUpgradePauses struct{ open map[string][]askuser.Pending }

func (f *fakeUpgradePauses) ListPendingAllForIdentity(_ context.Context, identityID string, _ int) ([]askuser.Pending, error) {
	return f.open[identityID], nil
}

type fakeUpgradeTasks map[string]cron.Task

func (f fakeUpgradeTasks) GetTask(_ context.Context, id string) (cron.Task, error) {
	task, ok := f[id]
	if !ok {
		return cron.Task{}, cron.ErrTaskNotFound
	}
	return task, nil
}

type closedPause struct{ owner, conversation, task, answer string }

type fakeUpgradeCloser struct {
	pauses *fakeUpgradePauses
	closed []closedPause
}

func (f *fakeUpgradeCloser) ExpireApprovalPause(ctx context.Context, conversationID, taskID, answer string) (cron.PauseClosed, error) {
	owner := identityctx.IdentityID(ctx)
	for i, p := range f.pauses.open[owner] {
		if p.ConversationID == conversationID && json.Valid(p.ResumeContext) && string(p.ResumeContext) == approvalContext(taskID) {
			f.pauses.open[owner] = append(f.pauses.open[owner][:i:i], f.pauses.open[owner][i+1:]...)
			f.closed = append(f.closed, closedPause{owner, conversationID, taskID, answer})
			return cron.PauseClosedNow, nil
		}
	}
	return cron.PauseNone, nil
}

// fakeUpgradeNotifier answers errs in turn, then err.
type fakeUpgradeNotifier struct {
	calls int
	errs  []error
	err   error
}

func (f *fakeUpgradeNotifier) NotifyConsentUpgrade(context.Context) (int, error) {
	f.calls++
	if len(f.errs) > 0 {
		err := f.errs[0]
		f.errs = f.errs[1:]
		return 0, err
	}
	return 0, f.err
}

func approvalContext(taskID string) string {
	return `{"type":"scheduled_task_approval","task_id":"` + taskID + `"}`
}

// A cancelled agent_job's creation pause, which 0166 left open, closes with the answer that says
// why; a pause of a task still waiting, a message review and a pause of a deleted task are left
// alone, and a second pass closes nothing.
func TestTheStaleCreationPauseIsClosedWithItsReason(t *testing.T) {
	const owner, other = "owner-1", "owner-2"
	pauses := &fakeUpgradePauses{open: map[string][]askuser.Pending{
		owner: {
			{Token: "stale", ConversationID: "conv-1", ResumeContext: json.RawMessage(approvalContext("cancelled-job"))},
			{Token: "waiting", ConversationID: "conv-1", ResumeContext: json.RawMessage(approvalContext("pending-job"))},
			{Token: "review", ConversationID: "conv-1", ResumeContext: json.RawMessage(`{"type":"message_draft","task_id":"cancelled-job"}`)},
			{Token: "gone", ConversationID: "conv-1", ResumeContext: json.RawMessage(approvalContext("deleted-job"))},
			{Token: "ask", ConversationID: "conv-1", ResumeContext: json.RawMessage(`not json`)},
		},
		other: {{Token: "other", ConversationID: "conv-2", ResumeContext: json.RawMessage(approvalContext("cancelled-reminder"))}},
	}}
	closer := &fakeUpgradeCloser{pauses: pauses}
	notices := &fakeUpgradeNotifier{}
	pass := consentUpgradePass{
		notices:    notices,
		identities: fakeUpgradeIdentities{owners: []identity.Identity{{ID: owner}, {ID: other}}},
		pauses:     pauses,
		tasks: fakeUpgradeTasks{
			"cancelled-job":      {ID: "cancelled-job", Kind: cron.KindAgentJob, Status: "cancelled"},
			"pending-job":        {ID: "pending-job", Kind: cron.KindAgentJob, Status: "pending_approval"},
			"cancelled-reminder": {ID: "cancelled-reminder", Kind: cron.KindReminder, Status: "cancelled"},
		},
		closer: closer,
	}

	pass.run(context.Background())
	want := closedPause{owner, "conv-1", "cancelled-job", "This task was cancelled when Aura was upgraded: an agent_job is now scheduled from its consent card. Ask the operator whether to schedule it again."}
	if len(closer.closed) != 1 || closer.closed[0] != want {
		t.Fatalf("closed %+v; want only %+v", closer.closed, want)
	}
	if notices.calls != 1 {
		t.Fatalf("the notices ran %d times; want once", notices.calls)
	}

	pass.run(context.Background())
	if len(closer.closed) != 1 || notices.calls != 2 {
		t.Fatalf("second pass closed %+v and ran the notices %d times; want nothing more closed", closer.closed, notices.calls)
	}
}

// A failed attempt is tried again until one completes or the attempts run out, and a stopping
// daemon ends the retries: a sidecar route mounts beside the boot, after the first attempt.
func TestTheConsentUpgradeRetriesWhileTheNoticesFail(t *testing.T) {
	notices := &fakeUpgradeNotifier{errs: []error{errors.New("no whatsapp tool yet"), errors.New("no whatsapp tool yet")}}
	pass := consentUpgradePass{notices: notices, identities: fakeUpgradeIdentities{}, pauses: &fakeUpgradePauses{},
		tasks: fakeUpgradeTasks{}, closer: &fakeUpgradeCloser{}, retryDelay: time.Millisecond}
	pass.run(context.Background())
	if notices.calls != 3 {
		t.Fatalf("attempts = %d; want two failures, then the one that completes", notices.calls)
	}

	notices.calls, notices.err = 0, errors.New("db down")
	pass.run(context.Background())
	if notices.calls != consentUpgradeAttempts {
		t.Fatalf("attempts = %d; want %d, then give up until the next start", notices.calls, consentUpgradeAttempts)
	}

	stopping, cancel := context.WithCancel(context.Background())
	cancel()
	notices.calls = 0
	pass.retryDelay = time.Hour
	pass.run(stopping)
	if notices.calls != 1 {
		t.Fatalf("attempts after the daemon stopped = %d; want the one already started", notices.calls)
	}
}
