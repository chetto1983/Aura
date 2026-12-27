package cron

// memory_tidy_kind_test.go pins what the weekly memory tidy is to the scheduler: a person's own
// task, which stops and goes with them, but one that only the cockpit's switch turns on and off
// (docs/superpowers/specs/2026-12-12-memory-tidy-system-job-design.md).

import (
	"context"
	"slices"
	"testing"
)

func TestTheMemoryTidyStopsAndGoesWithItsOwner(t *testing.T) {
	t.Parallel()
	for name, kinds := range map[string][]string{
		"pause on deactivation": identityKindsWithout(KindMessage),
		"delete on purge":       IdentityTaskKinds(),
	} {
		if !slices.Contains(kinds, string(KindMemoryTidy)) {
			t.Errorf("%s leaves the memory tidy behind: %v", name, kinds)
		}
	}
}

func TestOnlyTheSwitchReachesTheMemoryTidy(t *testing.T) {
	t.Parallel()
	for name, reaches := range map[string]func(TaskKind) bool{
		"IsUserManageableKind": IsUserManageableKind,
		"IsCancellableKind":    IsCancellableKind,
		"IsPausableKind":       IsPausableKind,
	} {
		if reaches(KindMemoryTidy) {
			t.Errorf("%s(memory_tidy) = true, want the switch to be its only control", name)
		}
	}
}

func TestStoreFakeListManageableTasksLeavesTheMemoryTidyOut(t *testing.T) {
	t.Parallel()
	tidy := schedulerTaskRow(t)
	tidy[1] = string(KindMemoryTidy)
	f := &cronFakeDBTX{queryRows: &cronFakeRows{rows: [][]any{schedulerTaskRow(t), tidy}}}

	got, err := storeWithFake(f).ListManageableTasks(context.Background())
	if err != nil {
		t.Fatalf("ListManageableTasks: %v", err)
	}
	if len(got) != 1 || got[0].Kind != KindReminder {
		t.Fatalf("board = %+v, want only the reminder", got)
	}
}

// Its report is generated text about what it read, so it is recorded in the same frame as an
// agent_job's, and it is never pushed into a turn the person is running.
func TestTheMemoryTidysReportIsFramedAndNotSteered(t *testing.T) {
	t.Parallel()
	recorder, steer := &fakeConversationRecorder{}, &fakeReportSteerer{}
	d := NewDispatch(map[TaskKind]Handler{KindMemoryTidy: &fakeHandler{summary: "Ho unito due voci."}}, DispatchDeps{
		Store: &fakeCompleter{}, ConversationRecorder: recorder, Steer: steer,
	})
	if err := d.Dispatch(context.Background(), tidyTask("conv-1"), &Claim{RunID: "run-1"}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(recorder.appended) != 1 || recorder.appended[0].report != "Ho unito due voci." {
		t.Fatalf("recorded %+v, want the report through AppendReportTurn", recorder.appended)
	}
	if len(steer.steered) != 0 {
		t.Fatalf("steered %+v, want nothing pushed into a running turn", steer.steered)
	}
}
