package cron

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// reminderPrefix is the author line every record of task "task-1", a reminder, starts with.
const reminderPrefix = "[Scheduled task reminder task-1]\n\n"

// fakeConversationRecorder captures what a finished run wrote back to the
// conversation it was scheduled from.
type fakeConversationRecorder struct {
	mu       sync.Mutex
	appended []recordedTurn
	err      error
}

// recordedTurn is one append. A report keeps its author line, its body and Aura's note apart,
// as the recorder receives them; text joins them the way a reader sees them.
type recordedTurn struct {
	conversationID string
	deliveryKey    string
	text           string
	report         string
	note           string
}

func (f *fakeConversationRecorder) AppendAssistantTurn(_ context.Context, conversationID, deliveryKey, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.appended = append(f.appended, recordedTurn{conversationID: conversationID, deliveryKey: deliveryKey, text: text})
	return nil
}

func (f *fakeConversationRecorder) AppendReportTurn(_ context.Context, conversationID, deliveryKey, author, report, note string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.appended = append(f.appended, recordedTurn{conversationID: conversationID, deliveryKey: deliveryKey, text: author + "\n\n" + report + note, report: report, note: note})
	return nil
}

// TestCompletedRunLandsInItsOriginConversation pins the defect measured live on
// 2026-08-26: an operator scheduled a reminder FROM THE COCKPIT, the run completed
// at 22:16:39 with summary "SPIKE101-DELIVERED", and the result was pushed to
// Telegram — the only channel in the tree that implements Deliverer. The cockpit
// conversation ended at "Promemoria programmato ✅" and never received the outcome,
// so the operator who asked at their desk had to look at their phone for the answer.
//
// scheduler_tasks.origin_conversation_id was recorded all along and is threaded into
// the Job; only the approval-pause path ever read it. The rule is LibreChat's (D-00):
// the conversation IS the channel — a finished detached run saves its message and the
// operator sees it when they look. The push stays for an absent operator; this is the
// half that was missing.
func TestCompletedRunLandsInItsOriginConversation(t *testing.T) {
	t.Parallel()

	recorder := &fakeConversationRecorder{}
	handler := &fakeHandler{summary: "SPIKE101-DELIVERED"}
	d := NewDispatch(map[TaskKind]Handler{KindReminder: handler}, DispatchDeps{
		Store:                &fakeCompleter{},
		ConversationRecorder: recorder,
	})

	task := Task{ID: "task-1", Kind: KindReminder, NotifyRoute: "stdout", OriginConversationID: "conv-1"}
	if err := d.Dispatch(context.Background(), task, &Claim{RunID: "run-1"}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	if len(recorder.appended) != 1 {
		t.Fatalf("appended %d turn(s) to the origin conversation, want 1 — the operator who scheduled from the cockpit never sees the outcome there", len(recorder.appended))
	}
	if recorder.appended[0].conversationID != "conv-1" {
		t.Errorf("appended to %q, want the task's origin conversation conv-1", recorder.appended[0].conversationID)
	}
	if got := recorder.appended[0].deliveryKey; got != "run:run-1" {
		t.Errorf("the record's delivery key is %q, want the run's: without one a message sent before the chat shows it leaves it on another branch", got)
	}
	if got, want := recorder.appended[0].text, reminderPrefix+"SPIKE101-DELIVERED"; got != want {
		t.Errorf("appended %q, want the run's summary under its author %q", got, want)
	}
}

func dispatchRecorded(t *testing.T, kind TaskKind) *fakeConversationRecorder {
	t.Helper()
	recorder := &fakeConversationRecorder{}
	d := NewDispatch(map[TaskKind]Handler{kind: &fakeHandler{summary: "Nessuna anomalia rilevata"}}, DispatchDeps{
		Store:                &fakeCompleter{},
		ConversationRecorder: recorder,
	})
	task := Task{ID: "01a221d9-2502-7170-afd4-b4ae70dbd81c", Kind: kind, NotifyRoute: "stdout", IdentityID: "id-1", OriginConversationID: "conv-1"}
	if err := d.Dispatch(context.Background(), task, &Claim{RunID: "run-1"}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(recorder.appended) != 1 {
		t.Fatalf("appended %d turn(s), want 1: the record is the durable copy whatever the push does", len(recorder.appended))
	}
	return recorder
}

// The record names its job, so a later turn knows whose report it reads.
func TestAnAgentJobsRecordNamesItsAuthor(t *testing.T) {
	t.Parallel()
	want := "[Scheduled task agent_job 01a221d9-2502-7170-afd4-b4ae70dbd81c]\n\nNessuna anomalia rilevata"
	if got := dispatchRecorded(t, KindAgentJob).appended[0].text; got != want {
		t.Fatalf("record = %q, want %q", got, want)
	}
}

// TestFailedRunAlsoLandsInItsOriginConversation mirrors the notify path's D-21 rule:
// a failure is exactly the outcome an operator must not have to go hunting for.
func TestFailedRunAlsoLandsInItsOriginConversation(t *testing.T) {
	t.Parallel()

	recorder := &fakeConversationRecorder{}
	handler := &fakeHandler{err: errors.New("boom")}
	d := NewDispatch(map[TaskKind]Handler{KindReminder: handler}, DispatchDeps{
		Store:                &fakeCompleter{},
		ConversationRecorder: recorder,
	})

	// Dispatch surfaces the handler's error to its caller; the recording is what this
	// test is about, so the error is expected rather than fatal.
	task := Task{ID: "task-1", Kind: KindReminder, NotifyRoute: "stdout", OriginConversationID: "conv-1"}
	if err := d.Dispatch(context.Background(), task, &Claim{RunID: "run-1"}); err == nil {
		t.Fatal("a failing handler must still surface its error")
	}
	if len(recorder.appended) != 1 {
		t.Fatalf("appended %d turn(s) for a FAILED run, want 1", len(recorder.appended))
	}
	if got := recorder.appended[0].text; got == "" {
		t.Error("a failed run appended empty text; the operator learns nothing")
	}
}

// TestFailedRunKeepsItsReport pins the defect measured live on 2026-12-12
// (verification/2026-12-12-memory-tidy-task1-skill-model-in-the-loop.md): a memory tidy wrote its
// whole report, one call of the run was refused, and the conversation received only "agent_job
// failed: refused calls…". The report reached agent_job_runs.summary and nothing the operator reads.
func TestFailedRunKeepsItsReport(t *testing.T) {
	t.Parallel()

	recorder := &fakeConversationRecorder{}
	handler := &fakeHandler{summary: "Memoria riordinata: 7 modifiche.", err: errors.New("refused calls: outside_consent: memory__memory_batch")}
	d := NewDispatch(map[TaskKind]Handler{KindAgentJob: handler}, DispatchDeps{
		Store:                &fakeCompleter{},
		ConversationRecorder: recorder,
	})

	task := Task{ID: "task-1", Kind: KindAgentJob, NotifyRoute: "stdout", OriginConversationID: "conv-1"}
	if err := d.Dispatch(context.Background(), task, &Claim{RunID: "run-1"}); err == nil {
		t.Fatal("a failing handler must still surface its error")
	}
	if len(recorder.appended) != 1 {
		t.Fatalf("appended %d turn(s), want 1", len(recorder.appended))
	}
	want := "Memoria riordinata: 7 modifiche.\n\nagent_job failed: refused calls: outside_consent: memory__memory_batch"
	if got := recorder.appended[0].report; got != want {
		t.Fatalf("report = %q, want the run's report and then its failure, %q", got, want)
	}
}

// TestHousekeepingSweepsDoNotLandInAConversation proves the explicit `none` route
// suppresses conversation projection even if malformed input carries an origin id.
func TestHousekeepingSweepsDoNotLandInAConversation(t *testing.T) {
	t.Parallel()

	recorder := &fakeConversationRecorder{}
	handler := &fakeHandler{summary: "identity purge ok: purged 0 expired identit(y/ies)"}
	d := NewDispatch(map[TaskKind]Handler{KindIdentityPurge: handler}, DispatchDeps{
		Store:                &fakeCompleter{},
		ConversationRecorder: recorder,
	})

	task := Task{ID: "task-1", Kind: KindIdentityPurge, NotifyRoute: "none", OriginConversationID: "conv-1"}
	if err := d.Dispatch(context.Background(), task, &Claim{RunID: "run-1"}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if got := len(recorder.appended); got != 0 {
		t.Fatalf("a routine housekeeping sweep appended %d turn(s) to a conversation", got)
	}
}

// TestUndeliveredPushIsSaidInTheOriginConversation pins the defect measured on the lab
// VM on 2026-10-05: a WhatsApp reminder whose send was refused still appeared in the
// cockpit conversation as plain text, which read as delivered while nothing had arrived.
// The failure may come from the route's notifier or from the origin channel itself.
func TestUndeliveredPushIsSaidInTheOriginConversation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		route   string
		deps    DispatchDeps
		wantTxt string
	}{
		{
			name:    "notifier refuses",
			route:   "whatsapp",
			deps:    DispatchDeps{Notifier: &captureNotifier{err: errors.New("Recipient must be provided")}},
			wantTxt: reminderPrefix + "drink water\n\nNot delivered via whatsapp yet, Aura will try again.",
		},
		{
			name:  "origin channel fails",
			route: "stdout",
			deps: DispatchDeps{Notifier: &captureNotifier{}, ChannelDeliverer: &scriptedDeliverer{byIdentity: map[string]struct {
				delivered bool
				err       error
			}{"id-1": {err: errors.New("telegram down")}}}},
			wantTxt: reminderPrefix + "drink water\n\nNot delivered via stdout yet, Aura will try again.",
		},
		{
			name:  "no try can deliver it",
			route: "stdout",
			deps: DispatchDeps{Notifier: &captureNotifier{}, ChannelDeliverer: &scriptedDeliverer{byIdentity: map[string]struct {
				delivered bool
				err       error
			}{"id-1": {err: permanentErr{"blocked"}}}}},
			wantTxt: reminderPrefix + "drink water\n\nNot delivered via stdout.",
		},
		{
			name:  "the retry could not be queued",
			route: "whatsapp",
			deps: DispatchDeps{Notifier: &captureNotifier{err: errors.New("Recipient must be provided")},
				NotificationStore: &fakeNotificationStore{insertErr: errors.New("database down")}},
			wantTxt: reminderPrefix + "drink water\n\nNot delivered via whatsapp.",
		},
		{
			name:    "delivered",
			route:   "whatsapp",
			deps:    DispatchDeps{Notifier: &captureNotifier{}},
			wantTxt: reminderPrefix + "drink water",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			recorder := &fakeConversationRecorder{}
			deps := tc.deps
			deps.Store = &fakeNotificationStore{}
			deps.ConversationRecorder = recorder
			d := NewDispatch(map[TaskKind]Handler{KindReminder: &fakeHandler{summary: "drink water"}}, deps)

			task := Task{ID: "task-1", Kind: KindReminder, NotifyRoute: tc.route, IdentityID: "id-1", OriginConversationID: "conv-1"}
			if err := d.Dispatch(context.Background(), task, &Claim{RunID: "run-1"}); err != nil {
				t.Fatalf("an undelivered push must not fail the run: %v", err)
			}
			if len(recorder.appended) != 1 || recorder.appended[0].text != tc.wantTxt {
				t.Fatalf("origin conversation got %+v, want one turn %q", recorder.appended, tc.wantTxt)
			}
		})
	}
}

// TestOriginRecordingFailureDoesNotFailTheRun holds the recorder to the same
// contract the ledger has: the work already happened, so a failure to write the
// operator-facing copy is a WARN, never a run failure.
func TestOriginRecordingFailureDoesNotFailTheRun(t *testing.T) {
	t.Parallel()

	recorder := &fakeConversationRecorder{err: errors.New("pool exhausted")}
	handler := &fakeHandler{summary: "done"}
	d := NewDispatch(map[TaskKind]Handler{KindReminder: handler}, DispatchDeps{
		Store:                &fakeCompleter{},
		ConversationRecorder: recorder,
	})

	task := Task{ID: "task-1", Kind: KindReminder, NotifyRoute: "stdout", OriginConversationID: "conv-1"}
	if err := d.Dispatch(context.Background(), task, &Claim{RunID: "run-1"}); err != nil {
		t.Fatalf("a failed conversation write must not fail the run: %v", err)
	}
}

// No notification is not no news: a followed mail is told once, so it is written in the chat all the
// same. The other kinds keep their outcome on the run ledger.
func TestOnlyAFollowedMailIsRecordedWithoutNotification(t *testing.T) {
	t.Parallel()
	for _, kind := range []TaskKind{KindReminder, KindAgentJob, KindMemoryTidy, KindMessage, KindProposals, KindMailFollow} {
		recorder := &fakeConversationRecorder{}
		h := &tellingHandler{summary: "open=1", notice: "x", record: "«Offerta»: ha scritto Mario."}
		d, claim := newDispatchFor(t, h, kind, DispatchDeps{Store: &fakeCompleter{}, ConversationRecorder: recorder})
		task := Task{ID: "t", Kind: kind, NotifyRoute: string(RouteNone), IdentityID: "id-1", OriginConversationID: "conv-1"}
		if err := d.Dispatch(t.Context(), task, claim); err != nil {
			t.Fatal(err)
		}
		if got := len(recorder.appended) == 1; got != (kind == KindMailFollow) {
			t.Errorf("%s: %d records", kind, len(recorder.appended))
		}
	}
}

// What failed, an account or an id among it, is for whoever keeps Aura: the record no longer holds it.
func TestAChannelsFailedPushIsLogged(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	channel := &accountChannel{results: map[int64]error{3: permanentErr{"send to 3: bot was blocked by the user"}}}
	dispatchToRecipients(t, channel, &captureNotifier{}, KindReminder, DispatchDeps{}, 3)
	if !strings.Contains(logs.String(), "send to 3: bot was blocked by the user") {
		t.Fatalf("log %q", logs.String())
	}
}
