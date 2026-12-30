package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/mailfollow"
)

func TestBindMailFollowNeedsADatabase(t *testing.T) {
	tool := &tools.MailFollowTool{}
	bindMailFollowTool(tool, &chatEnv{})
	if tool.Store != nil || tool.Mail != nil || tool.Zone != nil || tool.Ensure != nil {
		t.Fatalf("bound without a database: %+v", tool)
	}
	bindMailFollowTool(tool, &chatEnv{pool: &pgxpool.Pool{}, cfg: &config.Config{}})
	if tool.Store == nil || tool.Mail == nil || tool.Zone == nil || tool.Ensure == nil {
		t.Fatalf("not bound: %+v", tool)
	}
}

func TestMailFollowIsRegisteredWithoutADatabase(t *testing.T) {
	reg, handles := buildBaseRegistryWithHandles(config.LoadDB(), nil, nil)
	if _, ok := reg.Get("mail_follow"); !ok || handles.MailFollow == nil {
		t.Fatal("mail_follow must be listed, and its handle kept for serve boot")
	}
}

func followSweep(tasks *fakeLiveTasks, routes mailRoute) error {
	return ensureMailSweep(context.Background(), tasks, routes, time.UTC, taskOwner)
}

func noTelegram() mailRoute {
	return mailRoute{profiles: stubProfile{}, accounts: stubAccounts{err: fmt.Errorf("none: %w", pgx.ErrNoRows)}, threads: &stubThreads{}}
}

func linkedTelegram() mailRoute {
	return mailRoute{profiles: stubProfile{}, accounts: stubAccounts{account: telegram.Account{TelegramUserID: 42}}, threads: &stubThreads{}}
}

func TestMailFollowSweepIsCreatedOnce(t *testing.T) {
	tasks := &fakeLiveTasks{tasks: []cron.Task{{ID: "other", Kind: cron.KindMemoryTidy, Status: "active"}}}
	for range 2 {
		if err := followSweep(tasks, noTelegram()); err != nil {
			t.Fatal(err)
		}
	}
	if len(tasks.created) != 1 || tasks.moved != 0 {
		t.Fatalf("created %d, moved %d", len(tasks.created), tasks.moved)
	}
	got := tasks.created[0]
	if got.Kind != cron.KindMailFollow || got.IdentityID != taskOwner || got.Spec.Kind != cron.KindEvery ||
		got.Spec.EveryMinutes != 5 || got.NotifyRoute != "stdout" || string(got.Payload) != `{"text":"Mail seguite"}` {
		t.Fatalf("created %+v", got)
	}
}

// A linked Telegram gets the pushes in its thread, whose row exists before the first run.
func TestMailFollowSweepReportsInTheLinkedThread(t *testing.T) {
	tasks, threads := &fakeLiveTasks{}, &stubThreads{}
	routes := linkedTelegram()
	routes.threads = threads
	if err := followSweep(tasks, routes); err != nil {
		t.Fatal(err)
	}
	got, thread := tasks.created[0], telegram.ThreadConversationID(42)
	if got.NotifyRoute != "telegram" || got.OriginConversationID != thread || fmt.Sprint(got.TelegramRecipients) != "[42]" ||
		threads.ensured != thread || threads.identity != taskOwner {
		t.Fatalf("created %+v, ensured %q as %q", got, threads.ensured, threads.identity)
	}
}

// A sweep paused by a deactivation, or reporting where Telegram was not yet linked, is put right.
func TestMailFollowSweepIsMovedAndResumed(t *testing.T) {
	tasks := &fakeLiveTasks{tasks: []cron.Task{{ID: "sweep", Kind: cron.KindMailFollow, Status: "paused", NotifyRoute: "stdout"}}}
	if err := followSweep(tasks, linkedTelegram()); err != nil {
		t.Fatal(err)
	}
	got := tasks.tasks[0]
	if got.Status != "active" || got.NotifyRoute != "telegram" || got.OriginConversationID != telegram.ThreadConversationID(42) {
		t.Fatalf("task %+v", got)
	}
}

func TestMailFollowSweepFailsOrJoinsTheWinner(t *testing.T) {
	broken := errors.New("telegram store down")
	down := mailRoute{profiles: stubProfile{}, accounts: stubAccounts{err: broken}, threads: &stubThreads{}}
	tasks := &fakeLiveTasks{}
	if err := followSweep(tasks, down); !errors.Is(err, broken) || len(tasks.created) != 0 {
		t.Fatalf("err %v, created %d", err, len(tasks.created))
	}
	// Two follows at once: the other one's insert won.
	tasks = &fakeLiveTasks{lost: &cron.Task{ID: "won", Kind: cron.KindMailFollow, Status: "active"}}
	if err := followSweep(tasks, noTelegram()); err != nil {
		t.Fatalf("the winner's sweep is ensured: %v", err)
	}
}

func TestMailFollowHandlerNeedsADatabase(t *testing.T) {
	if handler := mailFollowHandler(&chatEnv{cfg: &config.Config{}}); handler.Watch != nil {
		t.Fatalf("handler %+v", handler)
	}
	if handler := mailFollowHandler(&chatEnv{pool: &pgxpool.Pool{}, cfg: &config.Config{}}); handler.Watch == nil {
		t.Fatal("no watch with a database")
	}
}

func TestMailFollowAnswersNeedADatabase(t *testing.T) {
	if answers := mailFollowAnswers(&chatEnv{cfg: &config.Config{}}); answers != nil {
		t.Fatalf("answers without a database: %+v", answers)
	}
	chat := &chatEnv{pool: &pgxpool.Pool{}, cfg: &config.Config{}}
	if mailFollowAnswers(chat) == nil {
		t.Fatal("no answers with a database")
	}
	if handler := mailFollowHandler(chat); handler.Watch.(routedSweep).MailFollows.(*mailfollow.Watch).Zone == nil {
		t.Fatal("the sweep has no time zone")
	}
}
