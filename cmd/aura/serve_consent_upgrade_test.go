package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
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
	pass := &consentUpgradePass{
		identities: fakeUpgradeIdentities{owners: []identity.Identity{{ID: owner}, {ID: other}}},
		pauses:     pauses,
		tasks: fakeUpgradeTasks{
			"cancelled-job":      {ID: "cancelled-job", Kind: cron.KindAgentJob, Status: "cancelled"},
			"pending-job":        {ID: "pending-job", Kind: cron.KindAgentJob, Status: "pending_approval"},
			"cancelled-reminder": {ID: "cancelled-reminder", Kind: cron.KindReminder, Status: "cancelled"},
		},
		closer: closer,
	}

	pass.closeStalePauses(context.Background())
	want := closedPause{owner, "conv-1", "cancelled-job", "This task was cancelled when Aura was upgraded: an agent_job is now scheduled from its consent card. Ask the operator whether to schedule it again."}
	if len(closer.closed) != 1 || closer.closed[0] != want {
		t.Fatalf("closed %+v; want only %+v", closer.closed, want)
	}

	pass.closeStalePauses(context.Background())
	if len(closer.closed) != 1 {
		t.Fatalf("second pass closed %+v; want nothing more closed", closer.closed)
	}
}

// A failed attempt is tried again until one completes or the attempts run out, and a stopping
// daemon ends the retries: a sidecar route mounts beside the boot, after the first attempt.
func TestTheConsentUpgradeRetriesWhileTheNoticesFail(t *testing.T) {
	notices := &fakeUpgradeNotifier{errs: []error{errors.New("no whatsapp tool yet"), errors.New("no whatsapp tool yet")}}
	pass := &consentUpgradePass{notices: notices, retryDelay: time.Millisecond}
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

// upgradeAccounts scripts a push per Telegram account, in turn; an account past its script is
// delivered. It counts every push an account received.
type upgradeAccounts struct {
	script map[int64][]error
	pushes map[int64]int
}

func (u *upgradeAccounts) DeliverToTelegramAccount(_ context.Context, _ string, account int64, _ string) (bool, error) {
	u.pushes[account]++
	if steps := u.script[account]; len(steps) > 0 {
		u.script[account] = steps[1:]
		if steps[0] != nil {
			return false, steps[0]
		}
	}
	return true, nil
}

func (u *upgradeAccounts) DeliverToIdentity(context.Context, string, string) (bool, error) {
	return false, nil
}

func (u *upgradeAccounts) DeliverToConversation(context.Context, string, string, string) (bool, error) {
	return false, nil
}

type blockedBot struct{}

func (blockedBot) Error() string   { return "telegram: bot blocked by the user" }
func (blockedBot) Permanent() bool { return true }

// upgradeLedger keeps owed-ness the way the store keeps it in the data, and fails the records
// it is told to, once each.
type upgradeLedger struct {
	tasks       []cron.Task
	recorded    map[string]int
	failsRecord map[string]bool
}

func (l *upgradeLedger) ConsentPausedAgentJobs(context.Context) ([]cron.Task, error) {
	var owed []cron.Task
	for _, task := range l.tasks {
		if l.recorded[task.ID] == 0 {
			owed = append(owed, task)
		}
	}
	return owed, nil
}

func (l *upgradeLedger) NotifyUpgradeOnce(ctx context.Context, task cron.Task, send func(context.Context) error) (bool, error) {
	if err := send(ctx); err != nil {
		return false, err
	}
	if l.failsRecord[task.ID] {
		l.failsRecord[task.ID] = false
		return false, errors.New("commit: connection reset")
	}
	l.recorded[task.ID]++
	return true, nil
}

func upgradedTelegramTask(id string, accounts ...int64) cron.Task {
	return cron.Task{ID: id, Kind: cron.KindAgentJob, NotifyRoute: string(cron.RouteTelegram),
		IdentityID: "0190b0de-0000-7000-8000-000000000001", TelegramRecipients: accounts,
		Payload: json.RawMessage(`{"goal":"report settimanale"}`), Status: "paused", PausedReason: cron.PausedByConsent}
}

// A notice settles once a push landed or every miss is permanent, so the retries of one start
// never reach a phone twice. Only a notice that reached nobody and may still reach someone is
// tried again; a push whose record failed is not repeated in the same start.
func TestAPartlyDeliveredUpgradeNoticeIsNotResent(t *testing.T) {
	channel := &upgradeAccounts{pushes: map[int64]int{}, script: map[int64][]error{
		2: {blockedBot{}},
		4: {errors.New("telegram: connection reset")},
		5: {blockedBot{}},
	}}
	ledger := &upgradeLedger{recorded: map[string]int{}, failsRecord: map[string]bool{"unrecorded": true}, tasks: []cron.Task{
		upgradedTelegramTask("partial", 1, 2),
		upgradedTelegramTask("unrecorded", 3),
		upgradedTelegramTask("transient", 4),
		upgradedTelegramTask("gone", 5),
	}}
	dispatch := cron.NewDispatch(nil, cron.DispatchDeps{ChannelDeliverer: channel, UpgradeNotices: ledger})
	pass := &consentUpgradePass{notices: dispatch, retryDelay: time.Millisecond}

	pass.run(context.Background())
	if want := map[int64]int{1: 1, 2: 1, 3: 1, 4: 2, 5: 1}; !maps.Equal(channel.pushes, want) {
		t.Fatalf("pushes per account = %v; want %v", channel.pushes, want)
	}
	if want := map[string]int{"partial": 1, "transient": 1, "gone": 1}; !maps.Equal(ledger.recorded, want) {
		t.Fatalf("recorded = %v; want %v, and the unrecorded push left owed for one duplicate at the next start", ledger.recorded, want)
	}
}

// The drain stops the notices while they wait between attempts, and joins them.
func TestTheConsentUpgradeStopsWithTheDrain(t *testing.T) {
	notices := &fakeUpgradeNotifier{err: errors.New("no whatsapp tool yet")}
	pass := &consentUpgradePass{notices: notices, retryDelay: time.Hour, stop: make(chan struct{})}
	pass.Start(context.Background())
	stopped := make(chan struct{})
	go func() {
		pass.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(consentUpgradeStopJoin / 2):
		t.Fatal("Stop did not end the notices waiting between attempts")
	}
	pass.wg.Wait()
	if notices.calls != 1 {
		t.Fatalf("attempts = %d; want the first one only", notices.calls)
	}
	pass.Stop()
	(*consentUpgradePass)(nil).Stop()
}
