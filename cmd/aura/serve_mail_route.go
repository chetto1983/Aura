// serve_mail_route.go is what the sweep of a person's mail runs on: the live `mail` mount, called as
// that person, and the task that reports where their mail does
// (docs/superpowers/specs/2026-12-21-mail-follow-ups-design.md).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/gofermail"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailfollow"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/onboarding"
)

// mailTasks is the part of *cron.Store the mail sweep's task needs.
type mailTasks interface {
	ListLiveTasksOfKind(ctx context.Context, identityID string, kind cron.TaskKind) ([]cron.Task, error)
	CreateTask(ctx context.Context, p cron.CreateTaskParams) (cron.Task, error)
	ResumeTask(ctx context.Context, id string, now time.Time) (time.Time, error)
	SetTaskDelivery(ctx context.Context, id, route, origin string, recipients []int64) error
}

// rerouteMailTask moves the mail sweep's task to where the person's mail reports now: they chose
// another place for their reminders, or linked a Telegram. When that cannot be read it stays where it is.
func rerouteMailTask(ctx context.Context, tasks mailTasks, routes mailRoute, identityID string, task cron.Task) error {
	delivery, err := routes.DeliveryFor(ctx, identityID)
	if err != nil {
		slog.Warn("mail follow-ups: where the person's mail reports could not be read; the sweep reports where it did",
			"identity_id", identityID, "task", task.ID, "err", err)
		return nil
	}
	if !delivery.movedFrom(task) {
		return nil
	}
	return tasks.SetTaskDelivery(ctx, task.ID, delivery.Route, delivery.OriginConversationID, delivery.TelegramRecipients)
}

// moveMailSweep moves the person's sweep, when they have one, to where their mail reports now. A move
// that fails is tried again by the next sweep.
func moveMailSweep(ctx context.Context, tasks mailTasks, routes mailRoute, identityID string) {
	live, err := tasks.ListLiveTasksOfKind(ctx, identityID, cron.KindMailFollow)
	if err == nil && len(live) > 0 {
		err = rerouteMailTask(ctx, tasks, routes, identityID, live[0])
	}
	if err != nil {
		slog.Warn("mail follow-ups: the sweep could not be moved; it reports where it did", "identity_id", identityID, "err", err)
	}
}

// mailMoveTimeout bounds the move a save of the profile waits for.
const mailMoveTimeout = 5 * time.Second

// mailMovingProfiles is the profile editor whose save moves the person's mail sweep.
type mailMovingProfiles struct {
	agui.ProfileEditor
	move func(ctx context.Context, identityID string)
}

// Replace saves, then moves: a move that fails takes nothing from the save.
func (p mailMovingProfiles) Replace(ctx context.Context, identityID string, a onboarding.Answers) error {
	if err := p.ProfileEditor.Replace(ctx, identityID, a); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mailMoveTimeout)
	defer cancel()
	p.move(ctx, identityID)
	return nil
}

// routedSweep puts the sweep where the person's mail reports before each tick. The run that ticks
// reports where it was claimed for, and the next one in the new place: that is how a choice made before
// Aura was updated, or a Telegram linked or removed, is followed without another save.
type routedSweep struct {
	handlers.MailFollows
	move func(ctx context.Context, identityID string)
}

// Tick moves, then sweeps.
func (s routedSweep) Tick(ctx context.Context, identityID string) (mailfollow.Outcome, error) {
	s.move(ctx, identityID)
	return s.MailFollows.Tick(ctx, identityID)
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

// profileAnswers is the seam over *onboarding.ProfileStore.
type profileAnswers interface {
	Load(ctx context.Context, identityID string) (onboarding.Answers, bool, error)
}

// telegramAccounts is the seam over *telegram.Store.
type telegramAccounts interface {
	GetAccountByIdentity(ctx context.Context, identityID string) (telegram.Account, error)
}

// channelThreads brings a channel thread's conversation into being.
type channelThreads interface {
	EnsureThread(ctx context.Context, conversationID string) error
}

// EnsureThread creates the Telegram thread's conversation under its deterministic id, as the first
// message would have.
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
// the task is told in the main chat.
func (d mailDelivery) movedFrom(task cron.Task) bool {
	if task.NotifyRoute != d.Route {
		return true
	}
	return d.Route == string(cron.RouteTelegram) &&
		(task.OriginConversationID != d.OriginConversationID || !slices.Equal(task.TelegramRecipients, d.TelegramRecipients))
}

// mailRoute finds where a person's mail task reports: the main chat when they want their reminders in
// Aura, and there without a notice when they want none, else their linked Telegram thread, else the main
// chat.
type mailRoute struct {
	profiles profileAnswers
	accounts telegramAccounts
	threads  channelThreads
}

func (r mailRoute) DeliveryFor(ctx context.Context, identityID string) (mailDelivery, error) {
	// Load and not DefaultNotify, which reads a failure as a choice never made.
	profile, _, err := r.profiles.Load(ctx, identityID)
	if err != nil {
		return mailDelivery{}, err
	}
	switch choice := profile.DefaultNotify; cron.NotifyRoute(choice) {
	case cron.RouteStdout, cron.RouteNone:
		return mailDelivery{Route: choice}, nil
	}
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
