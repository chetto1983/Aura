package cron

// mail_alert_kind_test.go pins what the important-mail alerts are to the scheduler: a person's own
// task, which stops and goes with them and which they can see in the task tool's list, but one
// that only the cockpit's switch turns on and off
// (docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md).

import (
	"context"
	"slices"
	"testing"
)

func TestTheMailAlertStopsAndGoesWithItsOwner(t *testing.T) {
	t.Parallel()
	for name, kinds := range map[string][]string{
		"pause on deactivation": pausableIdentityKinds(),
		"delete on purge":       identityTaskKinds(),
	} {
		if !slices.Contains(kinds, string(KindMailAlert)) {
			t.Errorf("%s leaves the mail alerts behind: %v", name, kinds)
		}
	}
}

// The task tool lists it, and nothing but the switch reaches it: a resume from the board, the
// agent or the CLI would skip the switch's marking of the inbox and alert the backlog.
func TestOnlyTheSwitchReachesTheMailAlert(t *testing.T) {
	t.Parallel()
	if !IsListedKind(KindMailAlert) {
		t.Error("the task tool does not list the mail alerts")
	}
	for name, reaches := range map[string]func(TaskKind) bool{
		"IsUserManageableKind": IsUserManageableKind,
		"IsCancellableKind":    IsCancellableKind,
		"IsAgentStoppableKind": IsAgentStoppableKind,
		"IsPausableKind":       IsPausableKind,
	} {
		if reaches(KindMailAlert) {
			t.Errorf("%s(mail_alert) = true, want the switch to be its only control", name)
		}
	}
	for _, kind := range []TaskKind{KindReminder, KindBackupPostgres, KindPIMWatch} {
		if !IsListedKind(kind) {
			t.Errorf("IsListedKind(%s) = false", kind)
		}
	}
	if IsListedKind(KindMemoryTidy) || IsListedKind(KindIdentityPurge) {
		t.Error("the list shows a task the person does not own")
	}
}

func TestStoreFakeListManageableTasksLeavesTheMailAlertOut(t *testing.T) {
	t.Parallel()
	alerts := schedulerTaskRow(t)
	alerts[1] = string(KindMailAlert)
	f := &cronFakeDBTX{queryRows: &cronFakeRows{rows: [][]any{schedulerTaskRow(t), alerts}}}

	got, err := storeWithFake(f).ListManageableTasks(context.Background())
	if err != nil {
		t.Fatalf("ListManageableTasks: %v", err)
	}
	if len(got) != 1 || got[0].Kind != KindReminder {
		t.Fatalf("board = %+v, want only the reminder", got)
	}
}

// On Telegram the alerts report in the person's thread, which /clear deletes and the task keeps;
// on the cockpit route a conversation of its own holds the record the agent reads for "aprila".
func TestTheMailAlertAnswersInItsThreadOrAConversationOfItsOwn(t *testing.T) {
	t.Parallel()
	if !answersInItsOwnConversation(KindMailAlert) {
		t.Fatal("the mail alerts have no conversation to record in")
	}
	handler := &fakeHandler{}
	convs := &fakeThreadRestorer{exists: map[string]bool{}, createID: "conv-other"}
	origins := &fakeTaskOrigins{}
	d := NewDispatch(map[TaskKind]Handler{KindMailAlert: handler}, DispatchDeps{
		Store: &fakeCompleter{}, ConversationRecorder: &fakeConversationRecorder{},
		TaskConversations: convs, TaskOrigins: origins,
	})
	task := Task{ID: "task-1", Kind: KindMailAlert, NotifyRoute: "telegram", IdentityID: "id-1", OriginConversationID: "thread"}
	if err := d.Dispatch(context.Background(), task, &Claim{RunID: "run-1"}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(convs.restored) != 1 || convs.restored[0] != "thread" || len(convs.created) != 0 || len(origins.set) != 0 {
		t.Fatalf("restored %v, created %+v, set %+v", convs.restored, convs.created, origins.set)
	}
}

// A quiet tick tells nothing, so neither the push nor the record fires every five minutes; its
// counts reach the run's ledger alone. An alert reaches both, the record framed by the handler.
func TestAQuietMailAlertTickReachesOnlyTheLedger(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		notice, record string
		pushes, turns  int
	}{
		"quiet":  {"", "", 0, 0},
		"alerts": {"📬 Gmail · Bob — Offerta", "framed alert", 1, 1},
	} {
		h := &tellingHandler{meta: HandlerMeta{Kind: KindMailAlert}, summary: "inbox=2 new=1",
			notice: c.notice, record: c.record}
		comp, notif, recorder := &fakeCompleter{}, &captureNotifier{}, &fakeConversationRecorder{}
		outcomes := &fakeOutcomeRecorder{}
		d, claim := newDispatchFor(t, h, KindMailAlert, DispatchDeps{Store: comp, Notifier: notif,
			ConversationRecorder: recorder, OutcomeRecorder: outcomes})
		task := Task{ID: "t", Kind: KindMailAlert, NotifyRoute: string(RouteWhatsApp), OriginConversationID: "conv-1"}
		if err := d.Dispatch(context.Background(), task, claim); err != nil {
			t.Fatalf("%s: Dispatch: %v", name, err)
		}
		if len(notif.texts) != c.pushes || len(recorder.appended) != c.turns {
			t.Fatalf("%s: pushed %q, recorded %+v", name, notif.texts, recorder.appended)
		}
		if len(comp.calls) != 1 || comp.calls[0].Summary != "inbox=2 new=1" {
			t.Fatalf("%s: ledger %+v", name, comp.calls)
		}
		// Not pausable, so no run of it is counted toward a pause the switch would not show.
		if len(outcomes.calls) != 0 {
			t.Fatalf("%s: outcomes %+v", name, outcomes.calls)
		}
	}
}
