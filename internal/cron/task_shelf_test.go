package cron

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// shelfRun is the order in which one run touched its conversation.
type shelfRun struct {
	fakeTaskConversations
	fakeConversationRecorder
	shelfErr error
	steps    []string
}

func (f *shelfRun) ShelveTaskConversation(_ context.Context, conversationID, identityID string) error {
	f.steps = append(f.steps, "shelve "+conversationID+" of "+identityID)
	return f.shelfErr
}

func (f *shelfRun) ShowTaskConversation(_ context.Context, conversationID, identityID string) error {
	f.steps = append(f.steps, "show "+conversationID+" of "+identityID)
	return f.shelfErr
}

func (f *shelfRun) AppendReportTurn(ctx context.Context, conversationID, deliveryKey, author, report, note string) error {
	f.steps = append(f.steps, "record "+conversationID)
	return f.fakeConversationRecorder.AppendReportTurn(ctx, conversationID, deliveryKey, author, report, note)
}

func (f *shelfRun) dispatch(task Task, h Handler) {
	d := NewDispatch(map[TaskKind]Handler{task.Kind: h}, DispatchDeps{
		Store: &fakeCompleter{}, ConversationRecorder: f, TaskConversations: f, TaskOrigins: &fakeTaskOrigins{},
	})
	_ = d.Dispatch(context.Background(), task, &Claim{RunID: "run-1"})
}

func tidyTask(origin string) Task {
	return Task{ID: "task-1", Kind: KindMemoryTidy, NotifyRoute: "stdout", IdentityID: "id-1",
		OriginConversationID: origin, Payload: []byte(`{"text":"Riordino della memoria"}`)}
}

func newShelfRun() *shelfRun {
	return &shelfRun{createID: "conv-own", exists: map[string]bool{"conv-own": true}}
}

// The tidy needs a conversation before it knows whether it has anything to say, so the one it
// opens stays off the person's list until it does (spec 2026-12-12).
func TestATidysConversationIsOffTheListUntilItSpeaks(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		origin, record string
		want           []string
	}{
		"silent first run":  {"", "", []string{"shelve conv-own of id-1"}},
		"first report":      {"", "Ho unito due voci.", []string{"shelve conv-own of id-1", "show conv-own of id-1", "record conv-own"}},
		"a later report":    {"conv-own", "Ho unito due voci.", []string{"show conv-own of id-1", "record conv-own"}},
		"silent, later run": {"conv-own", "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := newShelfRun()
			run.dispatch(tidyTask(c.origin), &tellingHandler{record: c.record})
			if !slices.Equal(run.steps, c.want) {
				t.Errorf("steps = %q, want %q", run.steps, c.want)
			}
		})
	}
}

// A shelf that fails costs a line in the chat list, or a report the person must look for in the
// archive. It never costs the run or the report.
func TestAShelfThatFailsLosesNothing(t *testing.T) {
	t.Parallel()
	run := newShelfRun()
	run.shelfErr = errors.New("connection refused")
	handler := &tellingHandler{record: "Ho unito due voci."}
	run.dispatch(tidyTask(""), handler)
	if handler.gotJob.OriginConversationID != "conv-own" || len(run.appended) != 1 {
		t.Fatalf("run in %q, recorded %+v", handler.gotJob.OriginConversationID, run.appended)
	}
}

func TestAnotherTasksConversationIsNeverShelved(t *testing.T) {
	t.Parallel()
	run := newShelfRun()
	run.dispatch(Task{ID: "task-1", Kind: KindAgentJob, NotifyRoute: "stdout", IdentityID: "id-1", Payload: []byte(dailyGoal)},
		&tellingHandler{record: "le notizie"})
	if !slices.Equal(run.steps, []string{"record conv-own"}) {
		t.Errorf("steps = %q, want the record alone", run.steps)
	}
}

// The person reads the record, so it opens with the task's title. The kind and the id an
// agent_job's record names are no use here: the agent's task tool cannot reach a tidy.
func TestATidysRecordIsSignedWithItsTitle(t *testing.T) {
	t.Parallel()
	run := newShelfRun()
	run.dispatch(tidyTask(""), &tellingHandler{record: "Ho unito due voci."})
	if got := run.appended[0].text; got != "Riordino della memoria\n\nHo unito due voci." {
		t.Errorf("record = %q", got)
	}
	untitled := tidyTask("")
	untitled.Payload = nil
	run = newShelfRun()
	run.dispatch(untitled, &tellingHandler{record: "Ho unito due voci."})
	if got := run.appended[0].text; got != "[Scheduled task memory_tidy task-1]\n\nHo unito due voci." {
		t.Errorf("record of a task with no title = %q", got)
	}
}

// wordedFailure carries the handler's own words for the person.
type wordedFailure struct{ error }

func (wordedFailure) FailureReport() string {
	return "Il riordino non è arrivato in fondo."
}

// The journal gets the cause and never the report, which holds the person's facts. The
// conversation gets the report and the handler's words, and never the cause.
func TestAFailureWithWordsKeepsItsCauseOutOfTheConversation(t *testing.T) {
	t.Parallel()
	for record, want := range map[string]string{
		"Ho unito due voci.": "Ho unito due voci.\n\nIl riordino non è arrivato in fondo.",
		"":                   "Il riordino non è arrivato in fondo.",
	} {
		run, journal := newShelfRun(), &captureNotifier{}
		d := NewDispatch(map[TaskKind]Handler{KindMemoryTidy: &tellingHandler{record: record, err: wordedFailure{errors.New("agent_job run: HTTP 502")}}},
			DispatchDeps{Store: &fakeNotificationStore{}, Notifier: journal, ConversationRecorder: run, TaskConversations: run, TaskOrigins: &fakeTaskOrigins{}})
		_ = d.Dispatch(context.Background(), tidyTask("conv-own"), &Claim{RunID: "run-1"})
		if len(run.appended) != 1 || run.appended[0].report != want {
			t.Errorf("recorded %+v, want %q", run.appended, want)
		}
		if got := journal.texts; !slices.Equal(got, []string{"memory_tidy failed: agent_job run: HTTP 502"}) {
			t.Errorf("journal = %q", got)
		}
	}
}
