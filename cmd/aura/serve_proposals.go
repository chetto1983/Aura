// serve_proposals.go wires what Aura would start from today: the page's data, the person's one task,
// which their first opening creates, and what a look already finds in its goal
// (docs/superpowers/specs/2026-12-27-proposals-design.md).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/board"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/mailfollow"
	"github.com/chetto1983/aura/internal/proposals"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// proposalsCron is three looks a day, in the person's zone.
const proposalsCron = "30 7,12,17 * * *"

// proposalTasks is the part of *cron.Store the page uses.
type proposalTasks interface {
	ListLiveTasksOfKind(ctx context.Context, identityID string, kind cron.TaskKind) ([]cron.Task, error)
	CreateTask(ctx context.Context, p cron.CreateTaskParams) (cron.Task, error)
	ResumeTask(ctx context.Context, id string, now time.Time) (time.Time, error)
}

// proposalRows is the part of *proposals.Store the page uses.
type proposalRows interface {
	Read(ctx context.Context, identityID string, now time.Time) (proposals.Page, error)
	Leave(ctx context.Context, identityID, id string) (bool, error)
}

type proposalsPage struct {
	tasks  proposalTasks
	store  proposalRows
	locale locale.Locale
	mayRun func(ctx context.Context, identityID string) (bool, error)
}

// newProposalsPage returns nil without a database.
func newProposalsPage(chat *chatEnv) *proposalsPage {
	if chat.pool == nil {
		return nil
	}
	return &proposalsPage{
		tasks: cron.New(chat.pool), store: proposals.NewStore(chat.pool), locale: chat.locale(), mayRun: mayRunAura(chat.pool),
	}
}

// mayRunAura asks whether an identity may run Aura.
func mayRunAura(pool *pgxpool.Pool) func(ctx context.Context, identityID string) (bool, error) {
	capabilities := identity.New(pool)
	return func(ctx context.Context, identityID string) (bool, error) {
		return capabilities.HasCapability(ctx, identityID, identity.CapAgentRun)
	}
}

// Read notes the opening before it schedules the first look, which skips a page nobody has opened.
// Who may not run Aura is offered nothing they could not start, and no look is made for them.
func (p *proposalsPage) Read(ctx context.Context, identityID string) (proposals.Page, error) {
	if allowed, err := p.mayRun(ctx, identityID); err != nil || !allowed {
		return proposals.Page{}, err
	}
	page, err := p.store.Read(ctx, identityID, time.Now())
	if err != nil {
		return proposals.Page{}, err
	}
	if err := p.ensureTask(ctx, identityID); err != nil {
		slog.Warn("proposals: the looks could not be scheduled", "identity_id", identityID, "err", err)
	}
	return page, nil
}

func (p *proposalsPage) Leave(ctx context.Context, identityID, id string) (bool, error) {
	return p.store.Leave(ctx, identityID, id)
}

// ensureTask creates the person's one task, its first look due at once, or resumes the one a
// deactivation of their account paused. A task another opening created or resumed first is as good.
func (p *proposalsPage) ensureTask(ctx context.Context, identityID string) error {
	live, err := p.tasks.ListLiveTasksOfKind(ctx, identityID, cron.KindProposals)
	if err != nil || len(live) > 0 && live[0].Status != "paused" {
		return err
	}
	if len(live) == 0 {
		if err := p.createTask(ctx, identityID); !db.IsUniqueViolation(err) {
			return err
		}
		return nil
	}
	if _, err := p.tasks.ResumeTask(ctx, live[0].ID, time.Now().UTC()); !errors.Is(err, cron.ErrTaskNotFound) {
		return err
	}
	return nil
}

func (p *proposalsPage) createTask(ctx context.Context, identityID string) error {
	schedule, err := cron.ParseSchedule(string(cron.KindCron), proposalsCron, 0, time.Time{}, p.locale.Location(ctx, identityID).String())
	if err != nil {
		return err
	}
	_, err = p.tasks.CreateTask(ctx, cron.CreateTaskParams{
		Kind: cron.KindProposals, Spec: schedule, Payload: []byte(`{"text":"Proposals"}`), NextRunAt: time.Now().UTC(),
		NotifyRoute: string(cron.RouteNone), IdentityID: identityID,
	})
	return err
}

// recentChats is how far back a look sees the person's chats.
const recentChats = 3 * 24 * time.Hour

func proposalsHandler(chat *chatEnv, deps handlers.AgentDeps) handlers.ProposalsHandler {
	rows, cards, follows := proposals.NewStore(chat.pool), board.New(chat.pool), mailfollow.NewStore(chat.pool)
	return handlers.ProposalsHandler{
		Job: handlers.AgentJobHandler{Deps: deps}, Store: rows, Locale: chat.locale(), MayRun: mayRunAura(chat.pool),
		Facts: func(ctx context.Context, identityID string, page proposals.Page) (string, error) {
			now := time.Now()
			facts := lookFacts{page: page}
			var err error
			if facts.chats, err = rows.Chats(ctx, identityID, now.Add(-recentChats)); err != nil {
				return "", err
			}
			if facts.follows, err = follows.List(ctx, identityID, time.Time{}); err != nil {
				return "", fmt.Errorf("list the follow-ups: %w", err)
			}
			if facts.cards, err = cards.Cards(ctx, identityID); err != nil {
				return "", fmt.Errorf("list the board's cards: %w", err)
			}
			return proposalFactsText(facts, now), nil
		},
	}
}

// lookFacts is what Aura already holds that a look starts from.
type lookFacts struct {
	page    proposals.Page
	chats   []proposals.Chat
	follows []mailfollow.Follow
	cards   []board.Card
}

const (
	lookLineRunes  = 200
	lookFactsRunes = 5000
)

// proposalFactsText writes the facts as short lines. The board's cards come last: they are the ones
// that can be many, and the text is cut at its end.
func proposalFactsText(f lookFacts, now time.Time) string {
	var out strings.Builder
	line := func(prefix, text string) {
		out.WriteString(prefix + utf8cut.EllipsizeRunes(utf8cut.OneLine(text), lookLineRunes) + "\n")
	}
	if len(f.page.Gone) > 0 {
		out.WriteString("## Proposals I already started or set aside\n")
		for _, title := range f.page.Gone {
			line("- ", title)
		}
	}
	if len(f.page.Items) > 0 {
		out.WriteString("## Your last proposals, still on the page\n")
		for _, item := range f.page.Items {
			line("- ", item.Title)
		}
	}
	if len(f.chats) > 0 {
		out.WriteString("## Our chats of the last three days, the latest first, with the last words of each of us\n")
		for _, chat := range f.chats {
			line("- ", chat.Title)
			line("  me: ", chat.Asked)
			line("  you: ", chat.Answered)
		}
	}
	expired := "## Mail I am still waiting on an answer to, past the day I expected it\n"
	for _, follow := range f.follows {
		if follow.State == mailfollow.StateExpired {
			out.WriteString(expired)
			expired = ""
			line("- ", fmt.Sprintf("%s: %s (by %s)", follow.Counterpart, follow.Subject, follow.Deadline.UTC().Format(time.DateOnly)))
		}
	}
	out.WriteString(tools.DueCards(f.cards, now))
	if out.Len() == 0 {
		return "Nothing."
	}
	return utf8cut.EllipsizeRunes(out.String(), lookFactsRunes)
}
