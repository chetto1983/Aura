// serve_mail_route.go is what the sweep of a person's mail runs on: the live `mail` mount, called as
// that person, and the task that reports where their mail does
// (docs/superpowers/specs/2026-12-21-mail-follow-ups-design.md).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/gofermail"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

// mailTasks is the part of *cron.Store the mail sweep's task needs.
type mailTasks interface {
	ListLiveTasksOfKind(ctx context.Context, identityID string, kind cron.TaskKind) ([]cron.Task, error)
	CreateTask(ctx context.Context, p cron.CreateTaskParams) (cron.Task, error)
	ResumeTask(ctx context.Context, id string, now time.Time) (time.Time, error)
	SetTaskDelivery(ctx context.Context, id, route, origin string, recipients []int64) error
}

// rerouteMailTask moves the mail sweep's task to where the person's mail reports now: a Telegram
// linked since it was created gets the pushes from here on.
func rerouteMailTask(ctx context.Context, tasks mailTasks, routes mailRoute, identityID string, task cron.Task) error {
	delivery, err := routes.DeliveryFor(ctx, identityID)
	if err != nil || !delivery.movedFrom(task) {
		return err
	}
	return tasks.SetTaskDelivery(ctx, task.ID, delivery.Route, delivery.OriginConversationID, delivery.TelegramRecipients)
}

// createMailTask schedules the mail sweep every five minutes, the scheduler's shortest, on the
// person's route.
func createMailTask(ctx context.Context, tasks mailTasks, routes mailRoute, loc *time.Location, identityID string) error {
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
	payload, err := json.Marshal(map[string]string{"text": mailFollowTitle})
	if err != nil {
		return err
	}
	_, err = tasks.CreateTask(ctx, cron.CreateTaskParams{
		Kind: cron.KindMailFollow, Spec: schedule, Payload: payload, NextRunAt: next,
		NotifyRoute: delivery.Route, IdentityID: identityID,
		OriginConversationID: delivery.OriginConversationID, TelegramRecipients: delivery.TelegramRecipients,
	})
	return err
}

func (c *chatEnv) mountHost(name string) func() *mcptools.MountedServer {
	return func() *mcptools.MountedServer { return c.liveMCP.Host(name) }
}

// mountCaller is a gofermail.Caller on a live mount, on the session of the identity in ctx.
type mountCaller struct {
	host func() *mcptools.MountedServer
}

var errMountNoIdentity = errors.New("a mount call needs an identity to scope to")

// Call answers an absent mount with gofermail.ErrNotConfigured, which is not a mount that failed.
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

// jsonAnswer is the tool's text when that is a JSON object, else its structured content, as the
// cockpit's CRM routes read an answer (agui crmBody): a server may send either.
func jsonAnswer(payload mcp.ToolPayload) string {
	text := strings.TrimSpace(payload.Text)
	textIsObject := strings.HasPrefix(text, "{") && json.Valid([]byte(text))
	if len(payload.Structured) > 0 && !textIsObject {
		return string(payload.Structured)
	}
	return payload.Text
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

// mailRoute finds where a person's mail task reports: their linked Telegram thread, else a
// conversation the task opens on its first run, with the cockpit as the delivery.
type mailRoute struct {
	accounts telegramAccounts
	threads  channelThreads
}

func (r mailRoute) DeliveryFor(ctx context.Context, identityID string) (mailDelivery, error) {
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
