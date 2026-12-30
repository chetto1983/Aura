// serve_mail_follow.go wires the mail follow-ups: the mail_follow tool, the sweep's handler and the
// identity's one mail_follow task (docs/superpowers/specs/2026-12-21-mail-follow-ups-design.md).
package main

import (
	"context"
	"errors"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/mailfollow"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/onboarding"
)

// mailFollowTitle is what the sweep's task says it does.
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
	return handlers.MailFollowHandler{Watch: routedSweep{
		MailFollows: &mailfollow.Watch{
			Store: mailfollow.NewStore(chat.pool),
			Mail:  mountCaller{host: chat.mountHost(mcpmanager.MailServerName)},
			Zone:  chat.locale().Location,
		},
		move: mailSweepMover(chat),
	}}
}

func mailSweepMover(chat *chatEnv) func(ctx context.Context, identityID string) {
	return func(ctx context.Context, identityID string) {
		moveMailSweep(ctx, cron.New(chat.pool), newMailRoute(chat), identityID)
	}
}

// profileEditor is the cockpit's read and write of the profile.
func profileEditor(chat *chatEnv) agui.ProfileEditor {
	profiles := onboarding.NewProfileStore(chat.pool)
	if chat.pool == nil {
		return profiles
	}
	return mailMovingProfiles{ProfileEditor: profiles, move: mailSweepMover(chat)}
}

func newMailRoute(chat *chatEnv) mailRoute {
	return mailRoute{profiles: onboarding.NewProfileStore(chat.pool), accounts: telegram.New(chat.pool), threads: chat}
}

// followAnswers applies a button press at the time it is made, in the person's zone.
type followAnswers struct {
	store *mailfollow.Store
	zone  func(ctx context.Context, identityID string) *time.Location
}

func (f followAnswers) Answer(ctx context.Context, identityID string, id int64, a mailfollow.Action) (mailfollow.Follow, error) {
	return f.store.Answer(ctx, identityID, id, a, time.Now().UTC(), f.zone(ctx, identityID))
}

// List is the person's follow-ups, their deadlines in the person's zone as Answer gives them.
func (f followAnswers) List(ctx context.Context, identityID string, closedSince time.Time) ([]mailfollow.Follow, error) {
	rows, err := f.store.List(ctx, identityID, closedSince)
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	loc := f.zone(ctx, identityID)
	for i := range rows {
		rows[i].Deadline = rows[i].Deadline.In(loc)
	}
	return rows, nil
}

// mailFollowAnswers is what Telegram's buttons and the cockpit answer to, nil without a database.
func mailFollowAnswers(chat *chatEnv) *followAnswers {
	if chat.pool == nil {
		return nil
	}
	return &followAnswers{store: mailfollow.NewStore(chat.pool), zone: chat.locale().Location}
}

// ensureMailFollowTask makes sure the person's sweep runs and reports where their mail does.
func ensureMailFollowTask(ctx context.Context, chat *chatEnv, identityID string) error {
	return ensureMailSweep(ctx, cron.New(chat.pool), newMailRoute(chat), chat.locale().Location(ctx, identityID), identityID)
}

// ensureMailSweep creates the identity's one sweep, or moves and resumes the one it has. A task
// another call created or resumed first is just as good.
func ensureMailSweep(ctx context.Context, tasks mailTasks, routes mailRoute, loc *time.Location, identityID string) error {
	live, err := tasks.ListLiveTasksOfKind(ctx, identityID, cron.KindMailFollow)
	if err != nil {
		return err
	}
	if len(live) == 0 {
		if err := createMailTask(ctx, tasks, routes, loc, identityID); !db.IsUniqueViolation(err) {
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
