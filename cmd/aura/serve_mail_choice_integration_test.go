//go:build db_integration

package main

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailfollow"
	"github.com/chetto1983/aura/internal/onboarding"
	"github.com/chetto1983/aura/internal/push"
)

// scriptedFollows is a sweep that tells what it is given, after during has run.
type scriptedFollows struct {
	notice, typed string
	during        func()
}

func (s *scriptedFollows) Tick(context.Context, string) (mailfollow.Outcome, error) {
	if s.during != nil {
		s.during()
	}
	return mailfollow.Outcome{Notice: s.notice, Typed: s.typed, Summary: "open=1"}, nil
}

// The choice of the settings page moves a followed mail from Telegram to the main chat and the phone,
// and back, on the real stores: a sweep that runs meanwhile tells where it began, and each line is told
// in one place.
func TestAFollowedMailFollowsTheChoiceToThePhone(t *testing.T) {
	homes, pool, owner, _ := taskHomes(t)
	ctx := identityctx.WithIdentityID(t.Context(), owner)
	devices := phoneOf(t, pool, owner)
	account := int64(uuid.New().ID())
	if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO aura.telegram_accounts (telegram_user_id, identity_id) VALUES ($1, $2)`, account, owner)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	thread := telegram.ThreadConversationID(account)
	main, err := homes.MainConversation(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}

	chat, tasks := &chatEnv{pool: pool, conv: homes.store, run: homes.runner}, cron.New(pool)
	t.Cleanup(func() { _ = tasks.DeleteIdentityTasks(context.Background(), owner) })
	choose := func(route string) {
		t.Helper()
		// As a request does: the page's context carries the identity, and nothing else.
		if err := profileEditor(chat).Replace(ctx, owner, onboarding.Answers{Name: "Anna", DefaultNotify: route}); err != nil {
			t.Fatal(err)
		}
	}
	choose("stdout")
	if live, err := tasks.ListLiveTasksOfKind(ctx, owner, cron.KindMailFollow); err != nil || len(live) != 0 {
		t.Fatalf("a person who follows no mail has %+v, %v", live, err)
	}
	choose("")
	if err := ensureMailFollowTask(ctx, chat, owner); err != nil {
		t.Fatal(err)
	}
	reports := func(when, route string) cron.Task {
		t.Helper()
		live, err := tasks.ListLiveTasksOfKind(ctx, owner, cron.KindMailFollow)
		if err != nil || len(live) != 1 || live[0].NotifyRoute != route {
			t.Fatalf("%s the sweeps are %+v, %v; want one on %s", when, live, err, route)
		}
		return live[0]
	}

	follows := &scriptedFollows{}
	dispatch := cron.NewDispatch(map[cron.TaskKind]cron.Handler{cron.KindMailFollow: handlerAdapter{
		inner: handlers.MailFollowHandler{Watch: routedSweep{MailFollows: follows, move: mailSweepMover(chat)}},
	}}, cron.DispatchDeps{Store: tasks, ConversationRecorder: homes, TaskConversations: homes, RunNotices: runNotifierOrNil(devices)})
	// sweep runs the task as it was claimed, and checks how many lines and notices there are after it.
	sweep := func(when string, task cron.Task, notice string, inThread, inMain, notices int) string {
		t.Helper()
		follows.notice = notice
		_, run, err := runTaskOn(t, dispatch, pool, task)
		if err != nil {
			t.Fatal(err)
		}
		var queued int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM aura.push_notices WHERE identity_id = $1`, owner).Scan(&queued); err != nil {
			t.Fatal(err)
		}
		if a, b := len(turnsOf(t, homes, owner, thread)), len(turnsOf(t, homes, owner, main)); a != inThread || b != inMain || queued != notices {
			t.Errorf("%s: %d lines on Telegram, %d in the main chat, %d notices; want %d, %d, %d", when, a, b, queued, inThread, inMain, notices)
		}
		return run.ID
	}
	reads := func(person, run string) push.RunNotice {
		t.Helper()
		// New stores: Aura may have been restarted since the line was written.
		notice, err := scheduledRuns{
			runs: cron.New(pool), conversations: conversationRecorder{store: homes.store}, telegram: telegram.New(pool),
		}.Run(t.Context(), person, run)
		if err != nil {
			t.Fatal(err)
		}
		return notice
	}

	follows.during = func() { choose("stdout") }
	first := sweep("the choice made during a sweep", reports("before the choice", "telegram"), "«uno»: ha scritto Ada.", 1, 0, 0)
	if got := reads(owner, first); got != (push.RunNotice{}) {
		t.Errorf("what Telegram told reads %+v", got)
	}
	follows.during = nil
	const line = "1. «<b>Ricambi</b> & co 🎂»: ha scritto Mario.\n2. «(senza oggetto)»: non risulta consegnata."
	second := sweep("the next sweep", reports("after the choice", "stdout"), line, 1, 1, 1)
	want := push.RunNotice{ConversationID: main, Kind: push.RunFollowedMail, Text: line}
	if got := reads(owner, second); got != want {
		t.Errorf("the notice reads %+v, want %+v", got, want)
	}
	if got := reads(uuid.NewString(), second); got != (push.RunNotice{}) {
		t.Errorf("another person reads %+v", got)
	}
	sweep("a sweep with no news", reports("later", "stdout"), "", 1, 1, 1)
	if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM aura.conversation_turns WHERE conversation_id = $1`, main)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := reads(owner, second); got != (push.RunNotice{}) {
		t.Errorf("a line that is gone reads %+v", got)
	}

	choose("telegram")
	sweep("back on Telegram", reports("after the second choice", "telegram"), "«tre»: ha scritto Ada.", 2, 0, 1)
	// A choice made before the update, or whose move failed: no save moves the sweep, the next one does.
	if err := onboarding.NewProfileStore(pool).Replace(ctx, owner, onboarding.Answers{DefaultNotify: "stdout"}); err != nil {
		t.Fatal(err)
	}
	sweep("a choice nobody moved the sweep for", reports("before it", "telegram"), "«quattro»: ha scritto Ada.", 3, 0, 1)
	sweep("the one after it", reports("after it", "stdout"), "«cinque»: ha scritto Ada.", 3, 1, 2)

	// No notification: the line is in the main chat, with the words to answer it, and neither the phone
	// nor Telegram is told, linked or not.
	const asks = "«sei»: nessuna risposta da Ada entro mar 22 dic."
	follows.typed = "Rispondi «non serve più»."
	choose("none")
	silent := sweep("no notification", reports("after the choice of none", "none"), asks, 3, 2, 2)
	if turns := turnsOf(t, homes, owner, main); agent.PlainRecord(turns[len(turns)-1]) != asks+"\n\n"+follows.typed {
		t.Errorf("the main chat says %q", turns)
	}
	if run, err := tasks.GetIdentityRun(ctx, owner, silent); err != nil || run.OriginConversationID != main {
		t.Errorf("the run names %s, %v; want the main chat", run.OriginConversationID, err)
	}
	if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM aura.telegram_accounts WHERE telegram_user_id = $1`, account)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	follows.typed = ""
	sweep("no notification and no Telegram", reports("still", "none"), "«sette»: ha scritto Ada.", 3, 3, 2)
	choose("stdout")
	sweep("back in Aura", reports("after it", "stdout"), "«otto»: ha scritto Ada.", 3, 4, 3)
	choose("none")
	sweep("no notification again", reports("after it", "none"), "«nove»: ha scritto Ada.", 3, 5, 3)
}
