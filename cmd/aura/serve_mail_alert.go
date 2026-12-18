// serve_mail_alert.go is the switch of a person's important-mail alerts: their one mail_alert task,
// created when they first turn it on, paused while it is off, with the mounts and the route its
// ticks run on (docs/superpowers/specs/2026-12-16-important-mail-alerts-design.md).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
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
	CancelTask(ctx context.Context, id string) error
	SetTaskDelivery(ctx context.Context, id, route, origin string, recipients []int64) error
}

// mailAlertWatch is the part of *mailalert.Watch the switch uses.
type mailAlertWatch interface {
	MarkSeen(ctx context.Context, identityID string) error
}

type mailAlertSettings interface {
	Settings(ctx context.Context, identityID string) (mailalert.Settings, error)
}

// mailAlertZones is a person's time zone; pimWatchLocale reads it from the profile.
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

// newMailAlertWatch is the tick's watch over the live `mail` and `crm` mounts, nil without a
// database. The mounts are asked for at each call: they come and go with the operator's installs.
func newMailAlertWatch(chat *chatEnv) *mailalert.Watch {
	if chat.pool == nil || chat.cfg == nil {
		return nil
	}
	return &mailalert.Watch{
		Mail:   mountCaller{host: chat.mountHost(mcpmanager.MailServerName)},
		CRM:    mailalert.CRMSearcher{Caller: mountCaller{host: chat.mountHost(mcpmanager.CRMServerName)}},
		Ledger: mailalert.NewStore(chat.pool),
		Zone:   chat.pimWatch().locale.Location,
	}
}

// mailAlertHandler is the tick's handler; without a database it answers each tick with an error.
func mailAlertHandler(chat *chatEnv) handlers.MailAlertHandler {
	if watch := newMailAlertWatch(chat); watch != nil {
		return handlers.MailAlertHandler{Watch: watch}
	}
	return handlers.MailAlertHandler{}
}

// newMailAlert returns nil where there is no database to keep the switch in.
func newMailAlert(chat *chatEnv) *mailAlert {
	watch := newMailAlertWatch(chat)
	if watch == nil {
		return nil
	}
	return &mailAlert{
		tasks: cron.New(chat.pool), watch: watch, settings: mailalert.NewStore(chat.pool),
		zones: chat.pimWatch().locale, routes: mailAlertRoute{accounts: telegram.New(chat.pool), threads: chat},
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

func (m *mailAlert) Status(ctx context.Context, identityID string) (agui.MailAlertStatus, error) {
	task, found, err := m.task(ctx, identityID)
	if err != nil {
		return agui.MailAlertStatus{}, err
	}
	settings, err := m.settings.Settings(ctx, identityID)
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
// where the person's mail reports now. The state is read again after: a second click that lost
// its race finds what the first one left, and only alerts that ended up on stop the old watch and
// digest, so the person is not told the same mail twice.
func (m *mailAlert) SetEnabled(ctx context.Context, identityID string, on bool) (agui.MailAlertStatus, error) {
	task, found, err := m.task(ctx, identityID)
	if err != nil {
		return agui.MailAlertStatus{}, err
	}
	switch {
	case on && found && task.Status == "active":
		err = m.reroute(ctx, identityID, task)
	case on:
		err = m.switchOn(ctx, identityID, task, found)
	case found && task.Status == "active":
		err = m.tasks.PauseTask(ctx, task.ID)
	}
	if err != nil && !db.IsUniqueViolation(err) && !errors.Is(err, cron.ErrTaskNotFound) {
		return agui.MailAlertStatus{}, err
	}
	status, err := m.Status(ctx, identityID)
	if err != nil || !on || !status.Enabled {
		return status, err
	}
	if err := m.cancelWatches(ctx, identityID); err != nil {
		return agui.MailAlertStatus{}, err
	}
	return status, nil
}

func (m *mailAlert) switchOn(ctx context.Context, identityID string, task cron.Task, found bool) error {
	if err := m.watch.MarkSeen(ctx, identityID); err != nil {
		return err
	}
	if !found {
		return m.create(ctx, identityID)
	}
	if err := m.reroute(ctx, identityID, task); err != nil {
		return err
	}
	_, err := m.tasks.ResumeTask(ctx, task.ID, time.Now().UTC())
	return err
}

// reroute moves the task to where the person's mail reports now: a Telegram linked after the
// switch-on gets the pushes from the next switch-on (I3).
func (m *mailAlert) reroute(ctx context.Context, identityID string, task cron.Task) error {
	delivery, err := m.routes.DeliveryFor(ctx, identityID)
	if err != nil || !delivery.movedFrom(task) {
		return err
	}
	return m.tasks.SetTaskDelivery(ctx, task.ID, delivery.Route, delivery.OriginConversationID, delivery.TelegramRecipients)
}

// create schedules the tick every five minutes, the scheduler's shortest, on the person's route.
func (m *mailAlert) create(ctx context.Context, identityID string) error {
	schedule, err := cron.ParseSchedule(string(cron.KindEvery), "", cron.MinScheduleEveryMinutes, time.Time{},
		m.zones.Location(ctx, identityID).String())
	if err != nil {
		return err
	}
	next, err := cron.NextRunAt(schedule, time.Now().UTC())
	if err != nil {
		return err
	}
	delivery, err := m.routes.DeliveryFor(ctx, identityID)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]string{"text": mailAlertTitle})
	if err != nil {
		return err
	}
	_, err = m.tasks.CreateTask(ctx, cron.CreateTaskParams{
		Kind: cron.KindMailAlert, Spec: schedule, Payload: payload, NextRunAt: next,
		NotifyRoute: delivery.Route, IdentityID: identityID,
		OriginConversationID: delivery.OriginConversationID, TelegramRecipients: delivery.TelegramRecipients,
	})
	return err
}

func (m *mailAlert) cancelWatches(ctx context.Context, identityID string) error {
	for _, kind := range []cron.TaskKind{cron.KindPIMWatch, cron.KindPIMDigest} {
		tasks, err := m.tasks.ListLiveTasksOfKind(ctx, identityID, kind)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if err := m.tasks.CancelTask(ctx, t.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// mountCaller is a mailalert.Caller on a live mount, on the session of the identity in ctx.
type mountCaller struct {
	host func() *mcptools.MountedServer
}

var errMountNoIdentity = errors.New("a mount call needs an identity to scope to")

// Call answers an absent mount with mailalert.ErrNotConfigured: a person without the CRM module
// is judged without CRM facts, not left unjudged (Ruling 4).
func (c mountCaller) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	if identityctx.IdentityID(ctx) == "" {
		return "", errMountNoIdentity
	}
	host := c.host()
	if host == nil {
		return "", mailalert.ErrNotConfigured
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
