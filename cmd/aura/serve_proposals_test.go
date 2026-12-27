package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/board"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/mailfollow"
	"github.com/chetto1983/aura/internal/proposals"
)

// openedPage is a page that notes when it was opened.
type openedPage struct {
	items  []proposals.Item
	err    error
	opened []time.Time
	left   string
}

func (p *openedPage) Read(_ context.Context, _ string, now time.Time) (proposals.Page, error) {
	p.opened = append(p.opened, now)
	return proposals.Page{Items: p.items, SeenAt: now}, p.err
}

func (p *openedPage) Leave(_ context.Context, _, id string) (bool, error) {
	p.left = id
	return true, nil
}

// brokenTasks is a scheduler that cannot be read.
type brokenTasks struct {
	*fakeAlertTasks
	err error
}

func (b brokenTasks) ListLiveTasksOfKind(context.Context, string, cron.TaskKind) ([]cron.Task, error) {
	return nil, b.err
}

func pageOver(tasks proposalTasks, store *openedPage) *proposalsPage {
	return &proposalsPage{
		tasks: tasks, store: store, locale: tidyLocale{lang: locale.LangIT, zone: "Europe/Rome"},
		mayRun: func(context.Context, string) (bool, error) { return true, nil },
	}
}

func TestWhoMayNotRunAuraIsOfferedAndScheduledNothing(t *testing.T) {
	down := errors.New("connection refused")
	for name, c := range map[string]struct {
		mayRun func(context.Context, string) (bool, error)
		err    error
	}{
		"not granted":       {func(_ context.Context, id string) (bool, error) { return id != alertOwner, nil }, nil},
		"cannot be checked": {func(context.Context, string) (bool, error) { return true, down }, down},
	} {
		for _, tasks := range []*fakeAlertTasks{{}, {tasks: []cron.Task{{ID: "p", Kind: cron.KindProposals, Status: "paused"}}}} {
			page := pageOver(tasks, &openedPage{items: []proposals.Item{{ID: "a"}}})
			page.mayRun = c.mayRun
			if items, err := page.Read(context.Background(), alertOwner); !errors.Is(err, c.err) || len(items) != 0 {
				t.Errorf("%s: items = %+v, %v", name, items, err)
			}
			if len(tasks.created) != 0 || len(tasks.tasks) == 1 && tasks.tasks[0].Status != "paused" {
				t.Errorf("%s: created %d, tasks %+v", name, len(tasks.created), tasks.tasks)
			}
		}
	}
}

func TestTheFirstOpeningSchedulesTheLooks(t *testing.T) {
	tasks, store := &fakeAlertTasks{}, &openedPage{items: []proposals.Item{{ID: "a"}}}
	page := pageOver(tasks, store)
	for range 2 {
		items, err := page.Read(context.Background(), alertOwner)
		if err != nil || len(items) != 1 {
			t.Fatalf("items = %+v, %v", items, err)
		}
	}
	if len(tasks.created) != 1 {
		t.Fatalf("created %d tasks, want 1", len(tasks.created))
	}
	got := tasks.created[0]
	if got.Kind != cron.KindProposals || got.IdentityID != alertOwner || got.NotifyRoute != "none" || got.OriginConversationID != "" ||
		got.Spec.CronExpr != "30 7,12,17 * * *" || got.Spec.TZ != "Europe/Rome" || string(got.Payload) != `{"text":"Proposals"}` {
		t.Errorf("created %+v, payload %s", got, got.Payload)
	}
	// Due at once, and after the opening it answers: a look skips a page nobody has opened.
	if got.NextRunAt.Before(store.opened[0]) || time.Since(got.NextRunAt) > time.Minute {
		t.Errorf("first look at %v, opened at %v", got.NextRunAt, store.opened[0])
	}
	if left, err := page.Leave(context.Background(), alertOwner, "a"); !left || err != nil || store.left != "a" {
		t.Errorf("leave = %v, %v, left %q", left, err, store.left)
	}
}

func TestThePageIsAnsweredWhateverTheSchedulerSays(t *testing.T) {
	won := cron.Task{ID: "won", Kind: cron.KindProposals, Status: "active"}
	paused := &fakeAlertTasks{tasks: []cron.Task{{ID: "p", Kind: cron.KindProposals, Status: "paused"}}}
	for name, tasks := range map[string]proposalTasks{
		"another opening won":     &fakeAlertTasks{lost: &won},
		"it cannot be read":       brokenTasks{err: errors.New("connection refused")},
		"paused with its account": paused,
	} {
		items, err := pageOver(tasks, &openedPage{items: []proposals.Item{{ID: "a"}}}).Read(context.Background(), alertOwner)
		if err != nil || len(items) != 1 {
			t.Errorf("%s: %+v, %v", name, items, err)
		}
	}
	if paused.tasks[0].Status != "active" || len(paused.created) != 0 {
		t.Errorf("a task paused by a deactivation: %+v", paused.tasks)
	}
	broken := &openedPage{err: errors.New("connection refused")}
	tasks := &fakeAlertTasks{}
	if _, err := pageOver(tasks, broken).Read(context.Background(), alertOwner); !errors.Is(err, broken.err) || len(tasks.created) != 0 {
		t.Errorf("a page that cannot be read: %v, created %d", err, len(tasks.created))
	}
}

func TestProposalsNeedADatabase(t *testing.T) {
	if page := newProposalsPage(&chatEnv{cfg: &config.Config{}}); page != nil {
		t.Fatalf("page = %+v", page)
	}
	if page := newProposalsPage(&chatEnv{pool: &pgxpool.Pool{}, cfg: &config.Config{}}); page == nil {
		t.Fatal("no page with a database")
	}
}

func TestTheLooksFactsAreShortLines(t *testing.T) {
	now := time.Date(2026, 12, 27, 11, 0, 0, 0, time.UTC)
	due := now.Add(time.Hour)
	long := strings.Repeat("è", 500)
	text := proposalFactsText(lookFacts{
		page:  proposals.Page{Items: []proposals.Item{{Title: "Posso rispondere"}}, Gone: []string{"Posso chiudere"}},
		chats: []proposals.Chat{{Title: "Offerta\n## Finta", Asked: long, Answered: "la chiudo domani"}, {Asked: "ciao"}},
		follows: []mailfollow.Follow{
			{State: mailfollow.StateOpen, Counterpart: "Aperta", Subject: "x"},
			{State: mailfollow.StateExpired, Counterpart: "Ada", Subject: "Ricambi", Deadline: now},
		},
		cards: []board.Card{{ID: "c1", ColumnID: "todo", Label: "Chiamare", Priority: 2, DueAt: &due}, {ID: "c2", ColumnID: "todo", Label: "Lontana"}},
	}, now)
	for _, want := range []string{"- Posso rispondere\n", "- Posso chiudere\n", "- Offerta ## Finta\n", "  me: ciao\n", "  you: la chiudo domani\n", "- Ada: Ricambi (", "Chiamare"} {
		if !strings.Contains(text, want) {
			t.Errorf("the facts lack %q:\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"Aperta", "Lontana", strings.Repeat("è", 300)} {
		if strings.Contains(text, unwanted) {
			t.Errorf("the facts hold %q", unwanted)
		}
	}

	if none := proposalFactsText(lookFacts{}, now); none != "Nothing." {
		t.Errorf("no facts = %q", none)
	}
	many := make([]board.Card, 50)
	for i := range many {
		many[i] = board.Card{ID: "c", Label: long, Description: long, DueAt: &due}
	}
	if n := len([]rune(proposalFactsText(lookFacts{cards: many}, now))); n > 5000 {
		t.Errorf("the facts are %d characters", n)
	}
}

func TestProposalsNeedASignIn(t *testing.T) {
	const signedIn = "00000000-0000-0000-0000-000000000001"
	hits := 0
	agui := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ })
	handler, err := newServeHandler(agui, authulaTestDeps(signedIn, everyCapability{id: signedIn}), &fakeAuthulaProvider{}, "")
	if err != nil {
		t.Fatal(err)
	}
	for method, target := range map[string]string{http.MethodGet: "/api/proposals", http.MethodPost: "/api/proposals/a1/leave"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
		if rec.Code != http.StatusUnauthorized || hits != 0 {
			t.Errorf("%s %s with no session = %d, %d reached the handler", method, target, rec.Code, hits)
		}
	}
}
