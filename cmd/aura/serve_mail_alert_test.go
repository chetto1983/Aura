package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
)

const alertOwner = "33333333-3333-3333-3333-333333333333"

// fakeAlertTasks keeps one person's live tasks of every kind, as the scheduler's store would.
type fakeAlertTasks struct {
	tasks   []cron.Task
	created []cron.CreateTaskParams
	moved   int
	// lost is the task another click created between this one's read and its insert.
	lost *cron.Task
}

func (f *fakeAlertTasks) ListLiveTasksOfKind(_ context.Context, identityID string, kind cron.TaskKind) ([]cron.Task, error) {
	if identityID != alertOwner {
		return nil, fmt.Errorf("asked for the tasks of %s", identityID)
	}
	var out []cron.Task
	for _, task := range f.tasks {
		if task.Kind == kind && (task.Status == "active" || task.Status == "paused") {
			out = append(out, task)
		}
	}
	return out, nil
}

func (f *fakeAlertTasks) CreateTask(_ context.Context, p cron.CreateTaskParams) (cron.Task, error) {
	if f.lost != nil {
		f.tasks = append(f.tasks, *f.lost)
		return cron.Task{}, fmt.Errorf("create: %w", &pgconn.PgError{Code: "23505"})
	}
	f.created = append(f.created, p)
	task := cron.Task{
		ID: "alert", Kind: p.Kind, Status: "active", TZ: p.Spec.TZ, NotifyRoute: p.NotifyRoute,
		OriginConversationID: p.OriginConversationID, TelegramRecipients: p.TelegramRecipients,
	}
	f.tasks = append(f.tasks, task)
	return task, nil
}

func (f *fakeAlertTasks) setStatus(id, from, to string) error {
	for i := range f.tasks {
		if f.tasks[i].ID == id && f.tasks[i].Status == from {
			f.tasks[i].Status = to
			return nil
		}
	}
	return fmt.Errorf("%s: %w", id, cron.ErrTaskNotFound)
}

func (f *fakeAlertTasks) PauseTask(_ context.Context, id string) error {
	return f.setStatus(id, "active", "paused")
}

func (f *fakeAlertTasks) ResumeTask(_ context.Context, id string, now time.Time) (time.Time, error) {
	return now, f.setStatus(id, "paused", "active")
}

func (f *fakeAlertTasks) SetTaskDelivery(_ context.Context, id, route, origin string, recipients []int64) error {
	for i := range f.tasks {
		if f.tasks[i].ID == id && (f.tasks[i].Status == "active" || f.tasks[i].Status == "paused") {
			f.moved++
			f.tasks[i].NotifyRoute, f.tasks[i].OriginConversationID, f.tasks[i].TelegramRecipients = route, origin, recipients
			return nil
		}
	}
	return fmt.Errorf("%s: %w", id, cron.ErrTaskNotFound)
}

type fakeMarker struct {
	marks int
	err   error
}

func (f *fakeMarker) MarkSeen(_ context.Context, identityID string) error {
	if identityID != alertOwner {
		return fmt.Errorf("marked the mail of %s", identityID)
	}
	f.marks++
	return f.err
}

type fakeAlertSettings struct {
	got      mailalert.Settings
	err      error
	clearErr error
	cleared  []string
}

func (f *fakeAlertSettings) ClearFailing(_ context.Context, identityID string, causes []string) error {
	if identityID != alertOwner {
		return fmt.Errorf("cleared the outage of %s", identityID)
	}
	if f.clearErr != nil {
		return f.clearErr
	}
	f.cleared = append(f.cleared, causes...)
	return nil
}

func (f *fakeAlertSettings) Get(context.Context, string) (mailalert.Settings, error) {
	return f.got, nil
}

func (f *fakeAlertSettings) SetThreshold(_ context.Context, _ string, threshold float64) error {
	f.got.Threshold = threshold
	return nil
}

func (f *fakeAlertSettings) Apply(_ context.Context, identityID string, c mailalert.Change) error {
	if identityID != alertOwner {
		return fmt.Errorf("set the settings of %s", identityID)
	}
	if f.err != nil {
		return f.err
	}
	if c.Sentence != nil {
		f.got.Sentence = *c.Sentence
	}
	if c.Memory != nil {
		f.got.Memory = *c.Memory
	}
	if c.Documents != nil {
		f.got.Documents = *c.Documents
	}
	return nil
}

func alertSwitch(tasks *fakeAlertTasks, marker *fakeMarker) *mailAlert {
	return &mailAlert{
		tasks: tasks, watch: marker, settings: &fakeAlertSettings{},
		zones:  tidyLocale{zone: "Europe/Rome"},
		routes: mailAlertRoute{accounts: stubAccounts{err: fmt.Errorf("none: %w", pgx.ErrNoRows)}, threads: &stubThreads{}},
	}
}

func TestSwitchOnMarksSeenAndLeavesOtherTasksAlone(t *testing.T) {
	tasks := &fakeAlertTasks{tasks: []cron.Task{{ID: "job", Kind: cron.KindAgentJob, Status: "active"}}}
	marker := &fakeMarker{}
	status, err := alertSwitch(tasks, marker).SetEnabled(context.Background(), alertOwner, true)
	if err != nil || !status.Enabled {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if marker.marks != 1 {
		t.Fatalf("marked the inbox %d times, want once", marker.marks)
	}
	if tasks.tasks[0].Status != "active" {
		t.Fatalf("another task is now %s", tasks.tasks[0].Status)
	}
	if len(tasks.created) != 1 {
		t.Fatalf("created %d tasks, want 1", len(tasks.created))
	}
	got := tasks.created[0]
	if got.Kind != cron.KindMailAlert || got.IdentityID != alertOwner || got.Spec.Kind != cron.KindEvery ||
		got.Spec.EveryMinutes != 5 || got.Spec.TZ != "Europe/Rome" || got.NotifyRoute != "stdout" || got.OriginConversationID != "" {
		t.Errorf("created %+v", got)
	}
	if string(got.Payload) != `{"text":"Posta importante"}` {
		t.Errorf("payload = %s", got.Payload)
	}
}

func TestTheAlertsReportInTheLinkedTelegramThread(t *testing.T) {
	tasks := &fakeAlertTasks{}
	alerts := alertSwitch(tasks, &fakeMarker{})
	threads := &stubThreads{}
	alerts.routes = mailAlertRoute{accounts: stubAccounts{account: telegram.Account{TelegramUserID: 42}}, threads: threads}
	if _, err := alerts.SetEnabled(context.Background(), alertOwner, true); err != nil {
		t.Fatal(err)
	}
	got := tasks.created[0]
	if got.NotifyRoute != "telegram" || got.OriginConversationID != telegram.ThreadConversationID(42) || fmt.Sprint(got.TelegramRecipients) != "[42]" {
		t.Fatalf("created %+v", got)
	}
	if threads.ensured != telegram.ThreadConversationID(42) || threads.identity != alertOwner {
		t.Fatalf("ensured %q as %q", threads.ensured, threads.identity)
	}
}

// I3: a person who links Telegram after switching on gets the pushes from the next switch-on,
// whether the alerts were off in between or still running.
func TestASwitchOnMovesTheRouteToALinkedTelegram(t *testing.T) {
	for _, offBetween := range []bool{true, false} {
		tasks := &fakeAlertTasks{}
		alerts := alertSwitch(tasks, &fakeMarker{})
		if _, err := alerts.SetEnabled(context.Background(), alertOwner, true); err != nil {
			t.Fatal(err)
		}
		if _, err := alerts.SetEnabled(context.Background(), alertOwner, true); err != nil || tasks.moved != 0 {
			t.Fatalf("an unchanged route was rewritten: moved %d, %v", tasks.moved, err)
		}
		if offBetween {
			if _, err := alerts.SetEnabled(context.Background(), alertOwner, false); err != nil {
				t.Fatal(err)
			}
		}
		alerts.routes = mailAlertRoute{accounts: stubAccounts{account: telegram.Account{TelegramUserID: 42}}, threads: &stubThreads{}}
		status, err := alerts.SetEnabled(context.Background(), alertOwner, true)
		if err != nil || !status.Enabled {
			t.Fatalf("status = %+v, %v", status, err)
		}
		got := tasks.tasks[0]
		if len(tasks.tasks) != 1 || got.NotifyRoute != "telegram" || got.OriginConversationID != telegram.ThreadConversationID(42) || fmt.Sprint(got.TelegramRecipients) != "[42]" {
			t.Fatalf("off between %v: task %+v", offBetween, got)
		}
	}
}

// A route that cannot be read leaves a paused alert off: it would push nowhere it should.
func TestARouteThatCannotBeReadLeavesTheAlertsOff(t *testing.T) {
	broken := errors.New("telegram store down")
	tasks := &fakeAlertTasks{tasks: []cron.Task{{ID: "alert", Kind: cron.KindMailAlert, Status: "paused", NotifyRoute: "stdout"}}}
	alerts := alertSwitch(tasks, &fakeMarker{})
	alerts.routes = mailAlertRoute{accounts: stubAccounts{err: broken}, threads: &stubThreads{}}
	if _, err := alerts.SetEnabled(context.Background(), alertOwner, true); !errors.Is(err, broken) || tasks.tasks[0].Status != "paused" {
		t.Fatalf("err %v, status %s", err, tasks.tasks[0].Status)
	}
}

// Running alerts whose new route cannot be read keep reporting where they did, so the click answers
// that they are on, as the tick does.
func TestARunningAlertWhoseRouteCannotBeReadStaysOn(t *testing.T) {
	tasks := &fakeAlertTasks{tasks: []cron.Task{{ID: "alert", Kind: cron.KindMailAlert, Status: "active", NotifyRoute: "stdout"}}}
	alerts := alertSwitch(tasks, &fakeMarker{})
	alerts.routes = mailAlertRoute{accounts: stubAccounts{err: errors.New("telegram store down")}, threads: &stubThreads{}}
	status, err := alerts.SetEnabled(context.Background(), alertOwner, true)
	if err != nil || !status.Enabled || tasks.moved != 0 || tasks.tasks[0].NotifyRoute != "stdout" {
		t.Fatalf("status %+v, err %v, moved %d, task %+v", status, err, tasks.moved, tasks.tasks[0])
	}
}

// m4: the agent is told where the alerts' control is, so it can tell the person.
func TestTheTaskToolNamesTheSwitchOfTheMailAlerts(t *testing.T) {
	err := unstoppable("t1", cron.KindMailAlert, "paused")
	if !strings.Contains(err.Error(), "cannot be paused") || !strings.Contains(err.Error(), "Impostazioni → Posta e calendario") {
		t.Fatalf("err = %v", err)
	}
	if got := unstoppable("t2", cron.KindBackupPostgres, "cancelled").Error(); got != "task t2 is a backup_postgres task, which cannot be cancelled" {
		t.Fatalf("err = %q", got)
	}
}

// Marking again on a running task would settle mail its next tick has still to judge; a resume
// marks again, since what came while it was off is the backlog.
func TestSwitchTwiceLeavesOneTask(t *testing.T) {
	tasks := &fakeAlertTasks{}
	marker := &fakeMarker{}
	alerts := alertSwitch(tasks, marker)
	for _, on := range []bool{true, true, false, false, true} {
		status, err := alerts.SetEnabled(context.Background(), alertOwner, on)
		if err != nil || status.Enabled != on {
			t.Fatalf("SetEnabled(%v) = %+v, %v", on, status, err)
		}
	}
	if len(tasks.created) != 1 || len(tasks.tasks) != 1 || marker.marks != 2 {
		t.Fatalf("created %d, kept %d tasks, marked %d times", len(tasks.created), len(tasks.tasks), marker.marks)
	}
}

// A paused task never ticks to end its outage: switching off ends it, whatever its cause, or the
// Activity panel would say the mail cannot be read while the alerts are off. Every off click ends
// it, the one on alerts already paused too: a clear that failed, an outage left from before, or a
// tick in flight that reopened one is ended by the next click.
func TestSwitchingOffEndsTheOutage(t *testing.T) {
	tasks := &fakeAlertTasks{tasks: []cron.Task{{ID: "alert", Kind: cron.KindMailAlert, Status: "active"}}}
	alerts := alertSwitch(tasks, &fakeMarker{})
	settings := &fakeAlertSettings{}
	alerts.settings = settings
	for range 2 {
		if status, err := alerts.SetEnabled(context.Background(), alertOwner, false); err != nil || status.Enabled {
			t.Fatalf("SetEnabled(false) = %+v, %v", status, err)
		}
	}
	slices.Sort(settings.cleared)
	if want := []string{"context", "context", "mail", "mail", "model", "model"}; !slices.Equal(settings.cleared, want) {
		t.Errorf("cleared %v, want every cause on each click: %v", settings.cleared, want)
	}
}

func TestAnOffClickRetriesAClearThatFailed(t *testing.T) {
	tasks := &fakeAlertTasks{tasks: []cron.Task{{ID: "alert", Kind: cron.KindMailAlert, Status: "active"}}}
	alerts := alertSwitch(tasks, &fakeMarker{})
	broken := errors.New("the database went away")
	settings := &fakeAlertSettings{clearErr: broken}
	alerts.settings = settings
	if _, err := alerts.SetEnabled(context.Background(), alertOwner, false); !errors.Is(err, broken) {
		t.Fatalf("SetEnabled(false) with the clear failing = %v, want %v", err, broken)
	}
	if tasks.tasks[0].Status != "paused" {
		t.Fatalf("alert = %s, want paused before the clear", tasks.tasks[0].Status)
	}
	settings.clearErr = nil
	if status, err := alerts.SetEnabled(context.Background(), alertOwner, false); err != nil || status.Enabled {
		t.Fatalf("second SetEnabled(false) = %+v, %v", status, err)
	}
	slices.Sort(settings.cleared)
	if want := []string{"context", "mail", "model"}; !slices.Equal(settings.cleared, want) {
		t.Errorf("cleared %v, want every cause on the click on paused alerts: %v", settings.cleared, want)
	}
}

func TestTwoSwitchClicksAtOnceReadAsOn(t *testing.T) {
	tasks := &fakeAlertTasks{lost: &cron.Task{ID: "other", Kind: cron.KindMailAlert, Status: "active"}}
	if status, err := alertSwitch(tasks, &fakeMarker{}).SetEnabled(context.Background(), alertOwner, true); err != nil || !status.Enabled {
		t.Fatalf("status = %+v, %v", status, err)
	}
}

// A mark that fails would leave the backlog to the first tick: the alerts stay off.
func TestAMarkThatFailsLeavesTheAlertsOff(t *testing.T) {
	broken := errors.New("an account cannot be read")
	tasks := &fakeAlertTasks{tasks: []cron.Task{{ID: "alert", Kind: cron.KindMailAlert, Status: "paused"}}}
	if _, err := alertSwitch(tasks, &fakeMarker{err: broken}).SetEnabled(context.Background(), alertOwner, true); !errors.Is(err, broken) {
		t.Fatalf("err = %v", err)
	}
	if len(tasks.created) != 0 || tasks.tasks[0].Status != "paused" {
		t.Fatalf("created %d, alert %s", len(tasks.created), tasks.tasks[0].Status)
	}
}

func TestTheAlertStatusCarriesTheSettings(t *testing.T) {
	alerts := alertSwitch(&fakeAlertTasks{}, &fakeMarker{})
	alerts.settings = &fakeAlertSettings{got: mailalert.Settings{Sentence: "clienti è", Memory: true}}
	status, err := alerts.Status(context.Background(), alertOwner)
	if err != nil || status.Enabled || status.Sentence != "clienti è" || !status.Memory || status.Documents {
		t.Fatalf("status = %+v, %v", status, err)
	}
}

func TestWithoutADatabaseThereAreNoMailAlerts(t *testing.T) {
	chat := &chatEnv{cfg: &config.Config{}}
	if alerts := newMailAlert(chat); alerts != nil {
		t.Fatalf("alerts = %+v", alerts)
	}
	if handler := mailAlertHandler(chat); handler.Watch != nil {
		t.Fatalf("handler = %+v", handler)
	}
}

func TestAMountCallNeedsAnIdentityAndAMount(t *testing.T) {
	caller := mountCaller{host: (&chatEnv{}).mountHost("mail")}
	if _, err := caller.Call(context.Background(), "list_accounts", nil); !errors.Is(err, errMountNoIdentity) {
		t.Fatalf("no identity: %v", err)
	}
	ctx := identityctx.WithIdentityID(context.Background(), alertOwner)
	if _, err := caller.Call(ctx, "list_accounts", nil); !errors.Is(err, gofermail.ErrNotConfigured) {
		t.Fatalf("no mount: %v", err)
	}
}

type stubAccounts struct {
	account telegram.Account
	err     error
}

func (s stubAccounts) GetAccountByIdentity(context.Context, string) (telegram.Account, error) {
	return s.account, s.err
}

type stubThreads struct {
	ensured  string
	identity string
	err      error
}

func (s *stubThreads) EnsureThread(ctx context.Context, conversationID string) error {
	s.ensured, s.identity = conversationID, identityctx.IdentityID(ctx)
	return s.err
}

func TestAnIdentityWithNoTelegramReportsInTheCockpit(t *testing.T) {
	routes := mailAlertRoute{accounts: stubAccounts{err: fmt.Errorf("none: %w", pgx.ErrNoRows)}, threads: &stubThreads{}}
	got, err := routes.DeliveryFor(context.Background(), "id-1")
	if err != nil || got.Route != "stdout" || got.OriginConversationID != "" {
		t.Fatalf("delivery = %+v, %v", got, err)
	}
}

// The thread's row must exist before the first run, or homeTask reads it as deleted.
func TestALinkedTelegramReportsInItsThreadAndTheThreadExists(t *testing.T) {
	threads := &stubThreads{}
	routes := mailAlertRoute{accounts: stubAccounts{account: telegram.Account{TelegramUserID: 42}}, threads: threads}
	got, err := routes.DeliveryFor(context.Background(), "id-1")
	if err != nil {
		t.Fatalf("delivery: %v", err)
	}
	want := telegram.ThreadConversationID(42)
	if got.Route != "telegram" || got.OriginConversationID != want || got.TelegramRecipients[0] != 42 {
		t.Fatalf("delivery = %+v", got)
	}
	if threads.ensured != want || threads.identity != "id-1" {
		t.Fatalf("ensured %q as %q", threads.ensured, threads.identity)
	}
}

func TestADeliveryThatCannotBeFoundSaysSo(t *testing.T) {
	broken := errors.New("broken")
	routes := mailAlertRoute{accounts: stubAccounts{err: broken}, threads: &stubThreads{}}
	if _, err := routes.DeliveryFor(context.Background(), "id-1"); !errors.Is(err, broken) {
		t.Fatalf("err = %v", err)
	}
	routes = mailAlertRoute{accounts: stubAccounts{account: telegram.Account{TelegramUserID: 42}}, threads: &stubThreads{err: broken}}
	if _, err := routes.DeliveryFor(context.Background(), "id-1"); !errors.Is(err, broken) {
		t.Fatalf("err = %v", err)
	}
}
