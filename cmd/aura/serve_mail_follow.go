// serve_mail_follow.go wires the mail follow-ups: the mail_follow tool, the sweep's handler and the
// identity's one mail_follow task (docs/superpowers/specs/2026-12-21-mail-follow-ups-design.md).
package main

import (
	"context"
	"errors"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/mailfollow"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// mailFollowTitle names the conversation a person without Telegram reads the follow-ups in.
const mailFollowTitle = "Mail seguite"

// bindMailFollowTool binds mail_follow to the follow-ups' store, the live `mail` mount, the person's
// zone and their sweep; without a database it stays unbound and answers "not available".
func bindMailFollowTool(tool *tools.MailFollowTool, chat *chatEnv) {
	if tool == nil || chat.pool == nil {
		return
	}
	tool.Store = mailfollow.NewStore(chat.pool)
	tool.Mail = mountCaller{host: chat.mountHost(mcpmanager.MailServerName)}
	tool.Zone = chat.locale().Location
	tool.Ensure = func(ctx context.Context, identityID string) error {
		return ensureMailFollowTask(ctx, chat, identityID)
	}
}

// mailFollowHandler is the sweep's handler. Without a database it answers each run with an error.
func mailFollowHandler(chat *chatEnv) handlers.MailFollowHandler {
	if chat.pool == nil {
		return handlers.MailFollowHandler{}
	}
	return handlers.MailFollowHandler{Watch: &mailfollow.Watch{
		Store: mailfollow.NewStore(chat.pool),
		Mail:  mountCaller{host: chat.mountHost(mcpmanager.MailServerName)},
		Zone:  chat.locale().Location,
	}}
}

// followAnswers applies a button press at the time it is made, in the person's zone.
type followAnswers struct {
	store *mailfollow.Store
	zone  func(ctx context.Context, identityID string) *time.Location
}

func (f followAnswers) Answer(ctx context.Context, identityID string, id int64, a mailfollow.Action) (mailfollow.Follow, error) {
	return f.store.Answer(ctx, identityID, id, a, time.Now().UTC(), f.zone(ctx, identityID))
}

// List is the person's follow-ups, for the cockpit's panel.
func (f followAnswers) List(ctx context.Context, identityID string, closedSince time.Time) ([]mailfollow.Follow, error) {
	return f.store.List(ctx, identityID, closedSince)
}

// mailFollowAnswers is what Telegram's buttons and the panel answer to, nil without a database.
func mailFollowAnswers(chat *chatEnv) *followAnswers {
	if chat.pool == nil {
		return nil
	}
	return &followAnswers{store: mailfollow.NewStore(chat.pool), zone: chat.locale().Location}
}

// ensureMailFollowTask makes sure the person's sweep runs and reports where their mail does.
func ensureMailFollowTask(ctx context.Context, chat *chatEnv, identityID string) error {
	routes := mailAlertRoute{accounts: telegram.New(chat.pool), threads: chat}
	return ensureMailSweep(ctx, cron.New(chat.pool), routes, chat.locale().Location(ctx, identityID),
		identityID, cron.KindMailFollow, mailFollowTitle)
}

// ensureMailSweep creates the identity's one task of kind, or moves and resumes the one it has. A
// task another call created or resumed first is just as good.
func ensureMailSweep(ctx context.Context, tasks mailAlertTasks, routes mailAlertRoute, loc *time.Location,
	identityID string, kind cron.TaskKind, title string,
) error {
	live, err := tasks.ListLiveTasksOfKind(ctx, identityID, kind)
	if err != nil {
		return err
	}
	if len(live) == 0 {
		if err := createMailTask(ctx, tasks, routes, loc, identityID, kind, title); !db.IsUniqueViolation(err) {
			return err
		}
		return nil
	}
	if err := rerouteMailTask(ctx, tasks, routes, identityID, live[0]); err != nil {
		return err
	}
	if live[0].Status != "paused" {
		return nil
	}
	if _, err := tasks.ResumeTask(ctx, live[0].ID, time.Now().UTC()); !errors.Is(err, cron.ErrTaskNotFound) {
		return err
	}
	return nil
}
