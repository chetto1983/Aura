// serve_mail_alert.go is the switch of a person's important-mail alerts: their one mail_alert task,
// created when they first turn it on, paused while it is off, with the mounts and the route its
// ticks run on (docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/settings"
)

// mailAlertTitle names the conversation a person without Telegram reads the alerts in. The notice
// is Italian (spec, Design), so its conversation is too.
const mailAlertTitle = "Posta importante"

// mailAlertTasks is the part of *cron.Store the switch uses.
type mailAlertTasks interface {
	ListLiveTasksOfKind(ctx context.Context, identityID string, kind cron.TaskKind) ([]cron.Task, error)
	CreateTask(ctx context.Context, p cron.CreateTaskParams) (cron.Task, error)
	PauseTask(ctx context.Context, id string) error
	ResumeTask(ctx context.Context, id string, now time.Time) (time.Time, error)
	SetTaskDelivery(ctx context.Context, id, route, origin string, recipients []int64) error
}

// mailAlertWatch is the part of *mailalert.Watch the switch uses.
type mailAlertWatch interface {
	MarkSeen(ctx context.Context, identityID string) error
}

// mailAlertSettings is the person's choices and the outage the alerts are in; *mailalert.Store
// keeps them.
type mailAlertSettings interface {
	mailalert.SettingsStore
	Apply(ctx context.Context, identityID string, change mailalert.Change) error
	ClearFailing(ctx context.Context, identityID string, causes []string) error
}

// mailAlertZones is a person's time zone; profileLocale reads it from the profile.
type mailAlertZones interface {
	Location(ctx context.Context, identityID string) *time.Location
}

type mailAlert struct {
	tasks    mailAlertTasks
	watch    mailAlertWatch
	settings mailAlertSettings
	zones    mailAlertZones
	routes   mailAlertRoute
}

// newMailAlertWatch is the watch over the live `mail` and `crm` mounts that the switch marks the
// inbox seen with, nil without a database. The mounts are asked for at each call: they come and go
// with the operator's installs.
func newMailAlertWatch(chat *chatEnv) *mailalert.Watch {
	if chat.pool == nil || chat.cfg == nil {
		return nil
	}
	return &mailalert.Watch{
		Mail:   mountCaller{host: chat.mountHost(mcpmanager.MailServerName)},
		CRM:    mailalert.CRMSearcher{Caller: mountCaller{host: chat.mountHost(mcpmanager.CRMServerName)}},
		Ledger: mailalert.NewStore(chat.pool),
		Zone:   chat.locale().Location,
	}
}

// mailAlertAnswers keeps the answers pressed on an alert on Telegram, nil without a database.
func mailAlertAnswers(chat *chatEnv) *mailalert.Store {
	if chat.pool == nil {
		return nil
	}
	return mailalert.NewStore(chat.pool)
}

// mailAlertHandler is the tick's handler: the watch with the person's settings, and as its arms
// the memory the turn preload reads, whatever name its recipe was installed under, and the library
// document_search reads; the decision route is read per tick. Without a database it answers each
// tick with an error.
func mailAlertHandler(chat *chatEnv) handlers.MailAlertHandler {
	watch := newMailAlertWatch(chat)
	if watch == nil {
		return handlers.MailAlertHandler{}
	}
	library := chat.toolHandles.Documents
	if library != nil && library.retrievalErr != nil {
		slog.Warn("mail alerts: the document library could not be built, the documents arm reads nothing",
			"error", library.retrievalErr)
	}
	watch.Settings = mailalert.NewStore(chat.pool)
	watch.Memory = boundedLookup(memoryArmLookup(mountCaller{host: chat.toolHandles.MemoryContext.mountedClient}))
	watch.Documents = boundedLookup(documentArmLookup(library))
	return handlers.MailAlertHandler{Watch: mailAlertTicker{
		watch: watch, route: mailAlertDecideRoute(chat),
		client: decide.Client{HTTP: &http.Client{Timeout: mailAlertDecideTimeout}},
	}}
}

// mailAlertDecideRoute reads the decision route the cockpit sets. A settings store that cannot be
// opened fails every tick: the route is unknown, and the baseline must not settle mail as quiet
// in its place.
func mailAlertDecideRoute(chat *chatEnv) func(ctx context.Context) (decide.Route, error) {
	store, err := settings.NewStore(chat.pool, chat.cfg.AuthulaSecret)
	if err != nil {
		slog.Warn("mail alerts: aura.settings cannot be opened, every tick fails", "error", err)
		return func(context.Context) (decide.Route, error) { return decide.Route{}, err }
	}
	return func(ctx context.Context) (decide.Route, error) {
		return settings.DecideRoute(ctx, store, bootDecideLookup)
	}
}

// bootDecideLookup answers the decide wiring's two names from the boot read, taken before the
// overlay, so a deleted AURA_DECIDE_MODEL row falls back to what the deployment named. Every other
// name, the services key's among them, reads the environment.
func bootDecideLookup(key string) (string, bool) {
	switch key {
	case "AURA_DECIDE_BASE_URL":
		return bootDecide().BaseURL, true
	case "AURA_DECIDE_MODEL":
		return bootDecide().Model, true
	default:
		return os.LookupEnv(key)
	}
}

// mailAlertTicker is the watch with the decision route read on every tick, as the cockpit may
// change it at any time. A route that is off gives a nil Decide, so the baseline decides; one that
// cannot be read fails the tick before any mail is read, and counts for the hour's alarm.
type mailAlertTicker struct {
	watch  *mailalert.Watch
	route  func(ctx context.Context) (decide.Route, error)
	client decide.Client
}

func (t mailAlertTicker) Tick(ctx context.Context, identityID string) (mailalert.Outcome, error) {
	d, err := t.decider(ctx)
	if err != nil {
		return t.watch.RouteUnreadable(ctx, identityID, err)
	}
	watch := *t.watch
	watch.Decide = d
	return watch.Tick(ctx, identityID)
}

// decider asks the route as openDecider does. A failure is logged by its class alone: an
// OpenRouter error's text carries the response body, and the mail stays unjudged for the next tick.
func (t mailAlertTicker) decider(ctx context.Context) (mailalert.Decider, error) {
	route, err := t.route(ctx)
	if err != nil {
		return nil, err
	}
	if route.Off() || route.BaseURL == "" {
		return nil, nil
	}
	return func(ctx context.Context, state string, q decide.Question) (decide.Answer, error) {
		answer, err := t.client.Choose(ctx, route, state, q)
		if err != nil && ctx.Err() == nil {
			slog.Warn("mail alerts: the decision model did not answer", "class", decide.ErrorClass(err))
		}
		return answer, err
	}, nil
}

// newMailAlert returns nil where there is no database to keep the switch in.
func newMailAlert(chat *chatEnv) *mailAlert {
	watch := newMailAlertWatch(chat)
	if watch == nil {
		return nil
	}
	return &mailAlert{
		tasks: cron.New(chat.pool), watch: watch, settings: mailalert.NewStore(chat.pool),
		zones: chat.locale(), routes: mailAlertRoute{accounts: telegram.New(chat.pool), threads: chat},
	}
}

func (c *chatEnv) mountHost(name string) func() *mcptools.MountedServer {
	return func() *mcptools.MountedServer { return c.liveMCP.Host(name) }
}

// task is the person's one alert task, active or paused, if they ever turned it on. The database
// keeps it to one (migration 0175).
func (m *mailAlert) task(ctx context.Context, identityID string) (cron.Task, bool, error) {
	tasks, err := m.tasks.ListLiveTasksOfKind(ctx, identityID, cron.KindMailAlert)
	if err != nil || len(tasks) == 0 {
		return cron.Task{}, false, err
	}
	return tasks[0], true, nil
}

// Apply sets what the person changed, the settings first, in one transaction, and the switch last.
// Switching on cannot be undone: it marks the inbox seen, so a settings write failing after it would
// answer an error with the alerts sending mail to the route, the consent the person believes they
// did not give. A switch that fails after the settings answers
// the error with the settings kept, which the next read shows.
func (m *mailAlert) Apply(ctx context.Context, identityID string, change agui.MailAlertChange) (agui.MailAlertStatus, error) {
	if change.Sentence != nil || change.Memory != nil || change.Documents != nil {
		kept := mailalert.Change{Sentence: change.Sentence, Memory: change.Memory, Documents: change.Documents}
		if err := m.settings.Apply(ctx, identityID, kept); err != nil {
			return agui.MailAlertStatus{}, err
		}
	}
	if change.Enabled != nil {
		if _, err := m.SetEnabled(ctx, identityID, *change.Enabled); err != nil {
			return agui.MailAlertStatus{}, err
		}
	}
	return m.Status(ctx, identityID)
}

func (m *mailAlert) Status(ctx context.Context, identityID string) (agui.MailAlertStatus, error) {
	task, found, err := m.task(ctx, identityID)
	if err != nil {
		return agui.MailAlertStatus{}, err
	}
	settings, err := m.settings.Get(ctx, identityID)
	if err != nil {
		return agui.MailAlertStatus{}, err
	}
	return agui.MailAlertStatus{
		Enabled:  found && task.Status == "active",
		Sentence: settings.Sentence, Memory: settings.Memory, Documents: settings.Documents,
	}, nil
}

// SetEnabled marks the last two days seen before the task can tick, so switching on alerts nothing
// already in the inbox; a mark that fails leaves the alerts off. An active task is not marked
// again: what arrived since its last tick is still to be judged. Each switch-on moves the task to
// where the person's mail reports now; a running task whose new route cannot be read stays on
// where it reported, and the click answers that it is on, which it is. The state is read again
// after: a second click that lost its race finds what the first one left.
func (m *mailAlert) SetEnabled(ctx context.Context, identityID string, on bool) (agui.MailAlertStatus, error) {
	task, found, err := m.task(ctx, identityID)
	if err != nil {
		return agui.MailAlertStatus{}, err
	}
	switch {
	case on && found && task.Status == "active":
		if err := rerouteMailTask(ctx, m.tasks, m.routes, identityID, task); err != nil {
			slog.Warn("mail alerts: the route could not be moved, the alerts report where they did", "error", err)
		}
	case on:
		err = m.switchOn(ctx, identityID, task, found)
	default:
		err = m.switchOff(ctx, identityID, task, found)
	}
	if err != nil && !db.IsUniqueViolation(err) && !errors.Is(err, cron.ErrTaskNotFound) {
		return agui.MailAlertStatus{}, err
	}
	return m.Status(ctx, identityID)
}

// switchOff pauses the alerts if they run and ends the outage they were in: only a tick that sees
// the cause working ends one, and a paused task never ticks, so the Activity panel would say for
// good that the mail cannot be read. Every off click clears, the one on paused alerts too, so a
// clear that failed or an outage a tick in flight reopened is ended by the next click.
func (m *mailAlert) switchOff(ctx context.Context, identityID string, task cron.Task, found bool) error {
	if found && task.Status == "active" {
		if err := m.tasks.PauseTask(ctx, task.ID); err != nil {
			return err
		}
	}
	return m.settings.ClearFailing(ctx, identityID, mailalert.Causes())
}

func (m *mailAlert) switchOn(ctx context.Context, identityID string, task cron.Task, found bool) error {
	if err := m.watch.MarkSeen(ctx, identityID); err != nil {
		return err
	}
	if !found {
		return createMailTask(ctx, m.tasks, m.routes, m.zones.Location(ctx, identityID), identityID, cron.KindMailAlert, mailAlertTitle)
	}
	if err := rerouteMailTask(ctx, m.tasks, m.routes, identityID, task); err != nil {
		return err
	}
	_, err := m.tasks.ResumeTask(ctx, task.ID, time.Now().UTC())
	return err
}

// rerouteMailTask moves a mail sweep's task to where the person's mail reports now: a Telegram
// linked since it was created gets the pushes from here on (I3).
func rerouteMailTask(ctx context.Context, tasks mailAlertTasks, routes mailAlertRoute, identityID string, task cron.Task) error {
	delivery, err := routes.DeliveryFor(ctx, identityID)
	if err != nil || !delivery.movedFrom(task) {
		return err
	}
	return tasks.SetTaskDelivery(ctx, task.ID, delivery.Route, delivery.OriginConversationID, delivery.TelegramRecipients)
}

// createMailTask schedules a mail sweep every five minutes, the scheduler's shortest, on the
// person's route. title names the conversation a person without Telegram reads it in.
func createMailTask(ctx context.Context, tasks mailAlertTasks, routes mailAlertRoute, loc *time.Location,
	identityID string, kind cron.TaskKind, title string,
) error {
	schedule, err := cron.ParseSchedule(string(cron.KindEvery), "", cron.MinScheduleEveryMinutes, time.Time{}, loc.String())
	if err != nil {
		return err
	}
	next, err := cron.NextRunAt(schedule, time.Now().UTC())
	if err != nil {
		return err
	}
	delivery, err := routes.DeliveryFor(ctx, identityID)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]string{"text": title})
	if err != nil {
		return err
	}
	_, err = tasks.CreateTask(ctx, cron.CreateTaskParams{
		Kind: kind, Spec: schedule, Payload: payload, NextRunAt: next,
		NotifyRoute: delivery.Route, IdentityID: identityID,
		OriginConversationID: delivery.OriginConversationID, TelegramRecipients: delivery.TelegramRecipients,
	})
	return err
}

// mountCaller is a gofermail.Caller on a live mount, on the session of the identity in ctx.
type mountCaller struct {
	host func() *mcptools.MountedServer
}

var errMountNoIdentity = errors.New("a mount call needs an identity to scope to")

// Call answers an absent mount with gofermail.ErrNotConfigured: a person without the CRM module
// is judged without CRM facts, not left unjudged (Ruling 4).
func (c mountCaller) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	if identityctx.IdentityID(ctx) == "" {
		return "", errMountNoIdentity
	}
	host := c.host()
	if host == nil {
		return "", gofermail.ErrNotConfigured
	}
	payload, err := host.CallTool(ctx, tool, args)
	if err != nil {
		return "", err
	}
	return jsonAnswer(payload), nil
}

// telegramAccounts is the seam over *telegram.Store.
type telegramAccounts interface {
	GetAccountByIdentity(ctx context.Context, identityID string) (telegram.Account, error)
}

// channelThreads brings a channel thread's conversation into being.
type channelThreads interface {
	EnsureThread(ctx context.Context, conversationID string) error
}

// EnsureThread creates the Telegram thread's conversation under its deterministic id. The first
// message would have, and until it does homeTask would read a missing row as a deleted origin.
func (c *chatEnv) EnsureThread(ctx context.Context, conversationID string) error {
	return c.run.EnsureConversation(ctx, conversationID)
}

// mailDelivery is where a person's mail task reports.
type mailDelivery struct {
	Route                string
	OriginConversationID string
	TelegramRecipients   []int64
}

// movedFrom reports whether d is not where task reports. A cockpit delivery names no conversation:
// a task that already reports in the cockpit keeps the one it opened.
func (d mailDelivery) movedFrom(task cron.Task) bool {
	if task.NotifyRoute != d.Route {
		return true
	}
	return d.Route == string(cron.RouteTelegram) &&
		(task.OriginConversationID != d.OriginConversationID || !slices.Equal(task.TelegramRecipients, d.TelegramRecipients))
}

// mailAlertRoute finds where a person's mail tasks report: their linked Telegram thread, else a
// conversation the task opens on its first run, with the cockpit as the delivery.
type mailAlertRoute struct {
	accounts telegramAccounts
	threads  channelThreads
}

func (r mailAlertRoute) DeliveryFor(ctx context.Context, identityID string) (mailDelivery, error) {
	account, err := r.accounts.GetAccountByIdentity(ctx, identityID)
	if errors.Is(err, pgx.ErrNoRows) {
		return mailDelivery{Route: string(cron.RouteStdout)}, nil
	}
	if err != nil {
		return mailDelivery{}, err
	}
	thread := telegram.ThreadConversationID(account.TelegramUserID)
	if err := r.threads.EnsureThread(identityctx.WithIdentityID(ctx, identityID), thread); err != nil {
		return mailDelivery{}, err
	}
	return mailDelivery{
		Route: string(cron.RouteTelegram), OriginConversationID: thread,
		TelegramRecipients: []int64{account.TelegramUserID},
	}, nil
}
