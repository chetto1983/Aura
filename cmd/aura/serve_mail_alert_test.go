package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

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
	tasks     []cron.Task
	created   []cron.CreateTaskParams
	cancelled []string
	moved     int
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

func (f *fakeAlertTasks) CancelTask(_ context.Context, id string) error {
	f.cancelled = append(f.cancelled, id)
	if err := f.setStatus(id, "active", "cancelled"); err == nil {
		return nil
	}
	return f.setStatus(id, "paused", "cancelled")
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
	got mailalert.Settings
	err error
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

func TestSwitchOnCancelsPIMWatchAndMarksSeen(t *testing.T) {
	tasks := &fakeAlertTasks{tasks: []cron.Task{
		{ID: "watch", Kind: cron.KindPIMWatch, Status: "active"},
		{ID: "digest", Kind: cron.KindPIMDigest, Status: "paused"},
		{ID: "job", Kind: cron.KindAgentJob, Status: "active"},
	}}
	marker := &fakeMarker{}
	status, err := alertSwitch(tasks, marker).SetEnabled(context.Background(), alertOwner, true)
	if err != nil || !status.Enabled {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if marker.marks != 1 {
		t.Fatalf("marked the inbox %d times, want once", marker.marks)
	}
	if fmt.Sprint(tasks.cancelled) != "[watch digest]" {
		t.Fatalf("cancelled %v, want the watch and the digest alone", tasks.cancelled)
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
	tasks := &fakeAlertTasks{tasks: []cron.Task{
		{ID: "watch", Kind: cron.KindPIMWatch, Status: "active"},
		{ID: "alert", Kind: cron.KindMailAlert, Status: "active", NotifyRoute: "stdout"},
	}}
	alerts := alertSwitch(tasks, &fakeMarker{})
	alerts.routes = mailAlertRoute{accounts: stubAccounts{err: errors.New("telegram store down")}, threads: &stubThreads{}}
	status, err := alerts.SetEnabled(context.Background(), alertOwner, true)
	if err != nil || !status.Enabled || tasks.moved != 0 || tasks.tasks[1].NotifyRoute != "stdout" {
		t.Fatalf("status %+v, err %v, moved %d, task %+v", status, err, tasks.moved, tasks.tasks[1])
	}
	if fmt.Sprint(tasks.cancelled) != "[watch]" {
		t.Fatalf("cancelled %v, want the watch", tasks.cancelled)
	}
}

// m7: a click that lost its race to an off click leaves the alerts off, so the watch stays.
func TestTheWatchStaysWhenTheAlertsEndUpOff(t *testing.T) {
	tasks := &fakeAlertTasks{
		tasks: []cron.Task{{ID: "watch", Kind: cron.KindPIMWatch, Status: "active"}},
		lost:  &cron.Task{ID: "other", Kind: cron.KindMailAlert, Status: "paused"},
	}
	status, err := alertSwitch(tasks, &fakeMarker{}).SetEnabled(context.Background(), alertOwner, true)
	if err != nil || status.Enabled || len(tasks.cancelled) != 0 {
		t.Fatalf("status %+v, cancelled %v, err %v", status, tasks.cancelled, err)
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

func TestTwoSwitchClicksAtOnceReadAsOn(t *testing.T) {
	tasks := &fakeAlertTasks{lost: &cron.Task{ID: "other", Kind: cron.KindMailAlert, Status: "active"}}
	if status, err := alertSwitch(tasks, &fakeMarker{}).SetEnabled(context.Background(), alertOwner, true); err != nil || !status.Enabled {
		t.Fatalf("status = %+v, %v", status, err)
	}
}

// A mark that fails would leave the backlog to the first tick: the alerts stay off, the watch runs on.
func TestAMarkThatFailsLeavesTheAlertsOff(t *testing.T) {
	broken := errors.New("an account cannot be read")
	tasks := &fakeAlertTasks{tasks: []cron.Task{
		{ID: "watch", Kind: cron.KindPIMWatch, Status: "active"},
		{ID: "alert", Kind: cron.KindMailAlert, Status: "paused"},
	}}
	if _, err := alertSwitch(tasks, &fakeMarker{err: broken}).SetEnabled(context.Background(), alertOwner, true); !errors.Is(err, broken) {
		t.Fatalf("err = %v", err)
	}
	if len(tasks.created) != 0 || len(tasks.cancelled) != 0 || tasks.tasks[1].Status != "paused" {
		t.Fatalf("created %d, cancelled %v, alert %s", len(tasks.created), tasks.cancelled, tasks.tasks[1].Status)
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
	if _, err := caller.Call(ctx, "list_accounts", nil); !errors.Is(err, mailalert.ErrNotConfigured) {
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
	routes := pimWatchRoutes{accounts: stubAccounts{account: telegram.Account{TelegramUserID: 42}}, threads: threads}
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
