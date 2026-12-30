package cron

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func tidyTask(origin string) Task {
	return Task{ID: "task-1", Kind: KindMemoryTidy, NotifyRoute: "stdout", IdentityID: "id-1",
		OriginConversationID: origin, Payload: []byte(`{"text":"Riordino della memoria"}`)}
}

// A quiet job works in a chat of its own, which it opens once and keeps, and what the tidy has to say
// is in the main chat. Nothing is ever written where it works, so that chat stays in the archive.
func TestAQuietJobWorksInItsOwnChatAndIsToldInTheMainOne(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		origin, record, works string
		opened                bool
	}{
		"first run":        {"", "Ho unito due voci.", "conv-own", true},
		"a later one":      {"kept", "Ho unito due voci.", "kept", false},
		"in a listed one":  {"listed", "Ho unito due voci.", "listed", false},
		"its chat is gone": {"deleted", "Ho unito due voci.", "conv-own", true},
		"nothing to say":   {"", "", "conv-own", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			convs := &fakeTaskConversations{createID: "conv-own", exists: map[string]bool{"kept": true, "listed": true}, listed: map[string]bool{"listed": true}}
			origins, recorder, handler := &fakeTaskOrigins{}, &fakeConversationRecorder{}, &tellingHandler{record: c.record}
			d := NewDispatch(map[TaskKind]Handler{KindMemoryTidy: handler}, DispatchDeps{
				Store: &fakeCompleter{}, ConversationRecorder: recorder, TaskConversations: convs, TaskOrigins: origins,
			})
			_ = d.Dispatch(t.Context(), tidyTask(c.origin), &Claim{RunID: "run-1"})
			if got := handler.gotJob.OriginConversationID; got != c.works {
				t.Errorf("it works in %q, want %q", got, c.works)
			}
			if c.opened != (origins.set["task-1"] == "conv-own") ||
				c.opened != slices.Equal(convs.created, []createdConversation{{identityID: "id-1", title: "Riordino della memoria"}}) {
				t.Errorf("opened %+v and kept %v, want one opened: %t", convs.created, origins.set, c.opened)
			}
			if told := len(recorder.appended) == 1 && recorder.appended[0].conversationID == "main"; told != (c.record != "") {
				t.Errorf("told %+v", recorder.appended)
			}
			if origins.runs["run-1"] != "main" {
				t.Errorf("the run names %v, want the main chat", origins.runs)
			}
		})
	}
}

// Without a chat to work in the job still runs, and its report is in the main chat.
func TestAQuietJobWithNoChatOfItsOwnStillReports(t *testing.T) {
	t.Parallel()
	recorder, handler := &fakeConversationRecorder{}, &tellingHandler{record: "Ho unito due voci."}
	d := NewDispatch(map[TaskKind]Handler{KindMemoryTidy: handler}, DispatchDeps{
		Store: &fakeCompleter{}, ConversationRecorder: recorder, TaskOrigins: &fakeTaskOrigins{},
		TaskConversations: &fakeTaskConversations{createErr: errors.New("connection refused")},
	})
	if err := d.Dispatch(t.Context(), tidyTask(""), &Claim{RunID: "run-1"}); err != nil {
		t.Fatal(err)
	}
	if handler.gotJob.OriginConversationID != "" || len(recorder.appended) != 1 || recorder.appended[0].conversationID != "main" {
		t.Errorf("worked in %q, told %+v", handler.gotJob.OriginConversationID, recorder.appended)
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
		run, journal := &fakeConversationRecorder{}, &captureNotifier{}
		d := NewDispatch(map[TaskKind]Handler{KindMemoryTidy: &tellingHandler{record: record, err: wordedFailure{errors.New("agent_job run: HTTP 502")}}},
			DispatchDeps{Store: &fakeNotificationStore{}, Notifier: journal, ConversationRecorder: run})
		_ = d.Dispatch(context.Background(), tidyTask("conv-own"), &Claim{RunID: "run-1"})
		if len(run.appended) != 1 || run.appended[0].report != want {
			t.Errorf("recorded %+v, want %q", run.appended, want)
		}
		if got := journal.texts; !slices.Equal(got, []string{"memory_tidy failed: agent_job run: HTTP 502"}) {
			t.Errorf("journal = %q", got)
		}
	}
}
