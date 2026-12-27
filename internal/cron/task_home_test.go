package cron

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
)

// fakeTaskConversations is a person's chats: the main one, "main" unless mainErr, the channel
// threads, which conversations still exist, and the one a quiet job opens.
type fakeTaskConversations struct {
	exists    map[string]bool
	existsErr error
	createID  string
	createErr error
	mainErr   error
	threads   map[string]bool
	threadErr error
	created   []createdConversation
	mains     []string
}

type createdConversation struct {
	identityID string
	title      string
}

func (f *fakeTaskConversations) ConversationExists(_ context.Context, conversationID, _ string) (bool, error) {
	if f.existsErr != nil {
		return false, f.existsErr
	}
	return f.exists[conversationID], nil
}

func (f *fakeTaskConversations) CreateTaskConversation(_ context.Context, identityID, title string) (string, error) {
	f.created = append(f.created, createdConversation{identityID: identityID, title: title})
	return f.createID, f.createErr
}

func (f *fakeTaskConversations) MainConversation(_ context.Context, identityID string) (string, error) {
	f.mains = append(f.mains, identityID)
	if f.mainErr != nil {
		return "", f.mainErr
	}
	return "main", nil
}

func (f *fakeTaskConversations) KeepChannelThread(_ context.Context, conversationID, _ string) (bool, error) {
	return f.threads[conversationID], f.threadErr
}

// fakeTaskOrigins records the conversation a quiet job keeps and the one a run is told in.
type fakeTaskOrigins struct {
	set, runs map[string]string
	err       error
}

func (f *fakeTaskOrigins) SetTaskOrigin(_ context.Context, taskID, conversationID string) error {
	return f.keep(&f.set, taskID, conversationID)
}

func (f *fakeTaskOrigins) SetRunConversation(_ context.Context, runID, conversationID string) error {
	return f.keep(&f.runs, runID, conversationID)
}

func (f *fakeTaskOrigins) keep(in *map[string]string, id, conversationID string) error {
	if f.err != nil {
		return f.err
	}
	if *in == nil {
		*in = map[string]string{}
	}
	(*in)[id] = conversationID
	return nil
}

// homeRig runs one task over a person's chats.
type homeRig struct {
	convs    fakeTaskConversations
	origins  fakeTaskOrigins
	handler  fakeHandler
	recorder fakeConversationRecorder
	notifier captureNotifier
}

func (r *homeRig) run(t *testing.T, task Task) {
	t.Helper()
	d := NewDispatch(map[TaskKind]Handler{task.Kind: &r.handler}, DispatchDeps{
		Store: &fakeCompleter{}, ConversationRecorder: &r.recorder, Notifier: &r.notifier,
		TaskConversations: &r.convs, TaskOrigins: &r.origins,
	})
	if err := d.Dispatch(t.Context(), task, &Claim{RunID: "run-1"}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
}

func (r *homeRig) toldIn() []string {
	var in []string
	for _, turn := range r.recorder.appended {
		in = append(in, turn.conversationID)
	}
	return in
}

func askedIn(kind TaskKind, origin string) Task {
	return Task{ID: "task-1", Kind: kind, NotifyRoute: string(RouteStdout), IdentityID: "id-1",
		OriginConversationID: origin, Payload: []byte(`{"text":"bevi acqua"}`)}
}

// Whatever chat a task was asked for in, and whatever became of it, its result is in the person's
// one main chat, and the run says so: the notice and the activity panel open what the run names. The
// task keeps the chat it was asked for in, which a cancel asks about (tools.TaskTool.cancelTarget).
func TestWhatAuraDoesOnHerOwnIsToldInTheMainChat(t *testing.T) {
	t.Parallel()
	for _, kind := range []TaskKind{KindReminder, KindAgentJob, KindMailFollow} {
		for name, origin := range map[string]string{
			"asked for nowhere": "", "in another chat": "living", "in a deleted one": "deleted", "in one of its own": "clock",
		} {
			t.Run(string(kind)+" "+name, func(t *testing.T) {
				t.Parallel()
				rig := &homeRig{handler: fakeHandler{summary: "fatto"}, convs: fakeTaskConversations{exists: map[string]bool{"living": true, "clock": true}}}
				rig.run(t, askedIn(kind, origin))
				if got := rig.toldIn(); !slices.Equal(got, []string{"main"}) || !slices.Equal(rig.convs.mains, []string{"id-1"}) {
					t.Errorf("told in %q, the main chat of %q asked for", got, rig.convs.mains)
				}
				if got := rig.handler.gotJob.OriginConversationID; got != "main" {
					t.Errorf("the run keyed its tool ledger on %q", got)
				}
				if want := map[string]string{"run-1": "main"}; !maps.Equal(rig.origins.runs, want) || len(rig.origins.set) != 0 {
					t.Errorf("the run names %v and the task moved to %v", rig.origins.runs, rig.origins.set)
				}
				if len(rig.convs.created) != 0 {
					t.Errorf("opened %+v", rig.convs.created)
				}
			})
		}
	}
}

func TestATaskAskedForInTheMainChatIsAlreadyHome(t *testing.T) {
	t.Parallel()
	rig := &homeRig{handler: fakeHandler{summary: "fatto"}}
	rig.run(t, askedIn(KindReminder, "main"))
	if got := rig.toldIn(); !slices.Equal(got, []string{"main"}) || len(rig.origins.runs) != 0 {
		t.Errorf("told in %q, moved %v", got, rig.origins.runs)
	}
}

// What was asked for on Telegram is told there, on every route and with the thread cleared since:
// KeepChannelThread brings it back under the only id the person's next message reaches.
func TestATaskAskedForOnAChannelIsToldThere(t *testing.T) {
	t.Parallel()
	for _, kind := range []TaskKind{KindReminder, KindAgentJob, KindMailFollow, KindMessage} {
		for _, route := range []NotifyRoute{RouteStdout, RouteTelegram} {
			rig := &homeRig{handler: fakeHandler{summary: "fatto"}, convs: fakeTaskConversations{threads: map[string]bool{"thread": true}}}
			task := askedIn(kind, "thread")
			task.NotifyRoute = string(route)
			rig.run(t, task)
			if got := rig.toldIn(); !slices.Equal(got, []string{"thread"}) || len(rig.convs.mains) != 0 || len(rig.origins.runs) != 0 {
				t.Errorf("%s on %s: told in %q, moved %v", kind, route, got, rig.origins.runs)
			}
		}
	}
}

// A scheduled message is told where its card is, for as long as that chat is there.
func TestAScheduledMessageStaysWithItsCard(t *testing.T) {
	t.Parallel()
	for origin, want := range map[string]string{"living": "living", "deleted": "main"} {
		rig := &homeRig{handler: fakeHandler{summary: "inviato"}, convs: fakeTaskConversations{exists: map[string]bool{"living": true}}}
		rig.run(t, askedIn(KindMessage, origin))
		if got := rig.toldIn(); !slices.Equal(got, []string{want}) {
			t.Errorf("with its chat %s the message is told in %q, want %s", origin, got, want)
		}
	}
}

// Enrolment hands the deployment's own sweeps to the first person, so the kind tells them, not the
// owner. A backup somebody asked for in a chat is told like the rest.
func TestTheInstallationsTasksAreToldToNobody(t *testing.T) {
	t.Parallel()
	nobodys, unowned := askedIn(KindReminder, ""), askedIn(KindReminder, "")
	nobodys.IdentityID, unowned.IdentityID = "local", ""
	for name, task := range map[string]Task{
		"a sweep in a person's name": askedIn(KindSandboxReap, ""), "a backup": askedIn(KindBackupPostgres, ""),
		"the installation's": nobodys, "with no owner": unowned,
	} {
		rig := &homeRig{handler: fakeHandler{summary: "fatto"}}
		rig.run(t, task)
		if got := rig.toldIn(); got != nil || len(rig.convs.mains) != 0 || len(rig.origins.runs) != 0 {
			t.Errorf("%s: told in %q, moved %v", name, got, rig.origins.runs)
		}
	}
	rig := &homeRig{handler: fakeHandler{summary: "fatto"}}
	rig.run(t, askedIn(KindBackupPostgres, "living"))
	if got := rig.toldIn(); !slices.Equal(got, []string{"main"}) {
		t.Errorf("a backup asked for in a chat is told in %q", got)
	}
}

// With no main chat to be had, or no way to tell a channel's thread, the run goes on and its push
// goes; its record stays in the chat it was asked for in, when there was one.
func TestARunGoesOnWithoutTheMainChat(t *testing.T) {
	t.Parallel()
	down := errors.New("pool exhausted")
	for name, c := range map[string]struct {
		origin string
		convs  fakeTaskConversations
		want   []string
	}{
		"no main chat, asked in another": {"living", fakeTaskConversations{mainErr: down}, []string{"living"}},
		"no main chat, asked nowhere":    {"", fakeTaskConversations{mainErr: down}, nil},
		"threads not read":               {"living", fakeTaskConversations{threadErr: down}, []string{"living"}},
		"a thread that stays deleted":    {"living", fakeTaskConversations{threads: map[string]bool{"living": true}, threadErr: down}, []string{"living"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rig := &homeRig{handler: fakeHandler{summary: "fatto"}, convs: c.convs}
			task := askedIn(KindReminder, c.origin)
			task.NotifyRoute = string(RouteWhatsApp)
			rig.run(t, task)
			if !rig.handler.ran || !slices.Equal(rig.notifier.texts, []string{"fatto"}) {
				t.Errorf("ran %t, pushed %q", rig.handler.ran, rig.notifier.texts)
			}
			if got := rig.toldIn(); !slices.Equal(got, c.want) || len(rig.origins.runs) != 0 {
				t.Errorf("told in %q, moved %v", got, rig.origins.runs)
			}
		})
	}
}

// A run whose new place cannot be written down is still told there.
func TestAnUnrecordedMoveLosesNoResult(t *testing.T) {
	t.Parallel()
	rig := &homeRig{handler: fakeHandler{summary: "fatto"}, origins: fakeTaskOrigins{err: errors.New("db down")}}
	rig.run(t, askedIn(KindReminder, "living"))
	if got := rig.toldIn(); !slices.Equal(got, []string{"main"}) {
		t.Errorf("told in %q", got)
	}
}

// TestATaskStaysWhereItIsWithoutBothDependencies: either seam missing means the dispatch can
// neither find nor record a conversation, so it moves nothing rather than half a move.
func TestATaskStaysWhereItIsWithoutBothDependencies(t *testing.T) {
	t.Parallel()
	convs := &fakeTaskConversations{createID: "conv-own"}
	for name, deps := range map[string]DispatchDeps{
		"no conversations": {Store: &fakeCompleter{}, TaskOrigins: &fakeTaskOrigins{}},
		"no origins":       {Store: &fakeCompleter{}, TaskConversations: convs},
	} {
		for _, kind := range []TaskKind{KindReminder, KindMemoryTidy} {
			told, workplace := NewDispatch(nil, deps).homeTask(t.Context(), askedIn(kind, "conv-1"), "run-1")
			if told.OriginConversationID != "conv-1" || workplace != "conv-1" {
				t.Errorf("%s: a %s is told in %q and works in %q", name, kind, told.OriginConversationID, workplace)
			}
		}
	}
	if len(convs.mains) != 0 || len(convs.created) != 0 {
		t.Errorf("asked for %v, opened %v", convs.mains, convs.created)
	}
}

// The log is the operator's only sign that a result is not where it should be, so each failure names
// the task and the cause. No t.Parallel: the capture swaps the process-wide default logger.
func TestEveryFailedMoveIsLogged(t *testing.T) {
	down := errors.New("pool exhausted")
	for name, c := range map[string]struct {
		kind    TaskKind
		convs   *fakeTaskConversations
		origins *fakeTaskOrigins
	}{
		"threads not read": {KindReminder, &fakeTaskConversations{threadErr: down}, &fakeTaskOrigins{}},
		"card's chat":      {KindMessage, &fakeTaskConversations{existsErr: down}, &fakeTaskOrigins{}},
		"no main chat":     {KindReminder, &fakeTaskConversations{mainErr: down}, &fakeTaskOrigins{}},
		"unrecorded":       {KindReminder, &fakeTaskConversations{}, &fakeTaskOrigins{err: down}},
		"no workplace":     {KindMemoryTidy, &fakeTaskConversations{createErr: down}, &fakeTaskOrigins{}},
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureSlog(t)
			d := NewDispatch(nil, DispatchDeps{Store: &fakeCompleter{}, TaskConversations: c.convs, TaskOrigins: c.origins})
			d.homeTask(t.Context(), askedIn(c.kind, "conv-1"), "run-1")
			for _, want := range []string{"pool exhausted", "task=task-1", "level=WARN"} {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("log %q lacks %q", logs.String(), want)
				}
			}
		})
	}
}

func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buf
}
