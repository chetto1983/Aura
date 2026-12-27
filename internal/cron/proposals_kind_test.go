package cron

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// The looks belong to a person and stop and go with them, but no board, list or panel shows them.
func TestTheLooksAreAPersonsAndNobodySeesThem(t *testing.T) {
	t.Parallel()
	for name, kinds := range map[string][]string{
		"pause on deactivation": identityKindsWithout(KindMessage),
		"delete on purge":       IdentityTaskKinds(),
	} {
		if !slices.Contains(kinds, string(KindProposals)) {
			t.Errorf("%s leaves the proposals behind", name)
		}
	}
	for name, reaches := range map[string]func(TaskKind) bool{
		"listed": IsListedKind, "cancellable": IsCancellableKind, "manageable": IsUserManageableKind, "pausable": IsPausableKind,
	} {
		if reaches(KindProposals) {
			t.Errorf("proposals is %s", name)
		}
	}
}

func proposalsTask() Task {
	return Task{ID: "task-1", Kind: KindProposals, NotifyRoute: string(RouteNone), IdentityID: "id-1", Payload: []byte(`{"text":"Idee per oggi"}`)}
}

// A look needs a conversation for its tool ledger, and leaves nothing in it: the one it opens goes to
// the archive and stays there, whether the look ends or fails.
func TestALookLeavesNothingInTheChatList(t *testing.T) {
	t.Parallel()
	for name, failure := range map[string]error{"ends": nil, "fails": errors.New("the answer holds no list")} {
		run, journal := newShelfRun(), &captureNotifier{}
		handler := &fakeHandler{meta: HandlerMeta{Kind: KindProposals}, summary: "proposals=2", err: failure}
		d := NewDispatch(map[TaskKind]Handler{KindProposals: handler}, DispatchDeps{
			Store: &fakeCompleter{}, Notifier: journal, ConversationRecorder: run, TaskConversations: run, TaskOrigins: &fakeTaskOrigins{},
		})
		_ = d.Dispatch(context.Background(), proposalsTask(), &Claim{RunID: "run-1"})
		if handler.gotJob.OriginConversationID != "conv-own" || !slices.Equal(run.steps, []string{"shelve conv-own of id-1"}) {
			t.Errorf("%s: run in %q, steps %q", name, handler.gotJob.OriginConversationID, run.steps)
		}
		if len(run.appended) != 0 || len(journal.texts) != 0 {
			t.Errorf("%s: recorded %+v, notified %q", name, run.appended, journal.texts)
		}
	}
}

// As a tidy's: the outcome ends a chain of retries, and nobody would know of a pause.
func TestALooksOutcomeIsRecordedAndNeverPausesIt(t *testing.T) {
	t.Parallel()
	h := &fakeHandler{meta: HandlerMeta{Kind: KindProposals}, err: errors.New("model is down")}
	rec := &fakeOutcomeRecorder{}
	d, c := newDispatchFor(t, h, KindProposals, DispatchDeps{
		Store: &fakeCompleter{}, Notifier: &captureNotifier{}, OutcomeRecorder: rec, PauseAfterFailures: new(1),
	})
	_ = d.Dispatch(context.Background(), proposalsTask(), c)
	if got := rec.calls; len(got) != 1 || got[0] != (recordedOutcome{taskID: "task-1"}) {
		t.Fatalf("recorded outcomes = %+v, want one failure that cannot pause", got)
	}
}
