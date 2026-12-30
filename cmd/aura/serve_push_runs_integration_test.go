//go:build db_integration

package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/push"
)

// phoneOf is the store of the devices, one of them the person's.
func phoneOf(t *testing.T, pool *pgxpool.Pool, owner string) *push.Store {
	t.Helper()
	devices, err := push.New(pool, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devices.Save(t.Context(), owner, push.Device{
		ID: uuid.NewString(), Endpoint: "https://fcm.googleapis.com/fcm/send/" + uuid.NewString(), Origin: "https://aura.example.it",
		P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), Auth: base64.RawURLEncoding.EncodeToString(make([]byte, 16)),
	}, false); err != nil {
		t.Fatal(err)
	}
	return devices
}

// A reminder from the scheduler to the notice, on the real stores: it is told in the chat it was asked
// for in, once however often its run is told, and that is where the notice points. With that chat
// deleted the next one is told in the main chat, with the task gone too. The person reads its words
// alone, the model its author. Nothing is told to another person, nor of a chat that is deleted.
func TestAReminderReachesTheNotice(t *testing.T) {
	homes, pool, owner, convID := taskHomes(t)
	ctx := identityctx.WithIdentityID(t.Context(), owner)
	devices := phoneOf(t, pool, owner)

	tasks := cron.New(pool)
	spec, err := cron.ParseSchedule("every", "", 5, time.Time{}, "Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	task, err := tasks.CreateTask(ctx, cron.CreateTaskParams{
		Kind: cron.KindReminder, Spec: spec, Payload: []byte(`{"text":"Chiama Mario"}`), NextRunAt: time.Now().Add(time.Hour),
		NotifyRoute: string(cron.RouteStdout), IdentityID: owner, OriginConversationID: convID,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tasks.DeleteIdentityTasks(context.Background(), owner) })
	dispatch := cron.NewDispatch(map[cron.TaskKind]cron.Handler{cron.KindReminder: handlerAdapter{inner: handlers.ReminderHandler{}}},
		cron.DispatchDeps{Store: tasks, ConversationRecorder: homes, TaskConversations: homes, RunNotices: runNotifierOrNil(devices)})
	reader := scheduledRuns{runs: tasks, conversations: homes, telegram: telegram.New(pool)}

	fire := func() string {
		t.Helper()
		id := uuid.New()
		var taskID pgtype.UUID
		if err := taskID.Scan(task.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := sqlc.New(pool).InsertRun(ctx, sqlc.InsertRunParams{ID: pgtype.UUID{Bytes: id, Valid: true}, TaskID: taskID}); err != nil {
			t.Fatal(err)
		}
		// Late, so that the scheduler's summary has words of its own.
		claim := &cron.Claim{RunID: id.String(), MissedSince: time.Now().Add(-time.Hour)}
		if err := dispatch.Dispatch(t.Context(), task, claim); err != nil {
			t.Fatal(err)
		}
		var queued int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM aura.push_notices WHERE identity_id = $1 AND kind = 'run' AND ref = $2`,
			owner, id.String()).Scan(&queued); err != nil || queued != 1 {
			t.Fatalf("%d notices of the run, %v; want one", queued, err)
		}
		return id.String()
	}
	reads := func(person, run string) push.RunNotice {
		t.Helper()
		notice, err := reader.Run(t.Context(), person, run)
		if err != nil {
			t.Fatal(err)
		}
		return notice
	}

	main, err := homes.MainConversation(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	want := push.RunNotice{ConversationID: convID, Kind: push.RunReminder, Text: "Chiama Mario"}
	first := fire()
	if got := reads(owner, first); got != want {
		t.Errorf("the first reminder reads %+v, want %+v", got, want)
	}
	if got := reads(uuid.NewString(), first); got != (push.RunNotice{}) {
		t.Errorf("another person reads %+v", got)
	}

	if err := homes.store.Delete(ctx, convID); err != nil {
		t.Fatal(err)
	}
	second := fire()
	if _, err := pool.Exec(ctx, `DELETE FROM aura.scheduler_tasks WHERE id = $1`, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := reads(owner, first); got != (push.RunNotice{}) {
		t.Errorf("with its chat deleted the first reminder reads %+v", got)
	}
	want.ConversationID = main
	if got := reads(owner, second); got != want {
		t.Errorf("with its task gone the second reminder reads %+v, want %+v", got, want)
	}
	turns, err := homes.store.LoadHistory(ctx, main)
	if err != nil || len(turns) != 1 {
		t.Fatalf("the main chat holds %+v, %v; want the second reminder", turns, err)
	}
	for _, turn := range turns {
		if !strings.HasPrefix(turn.Content, "[Scheduled task reminder "+task.ID+"]") || strings.HasPrefix(agent.PlainRecord(turn.Content), "[") {
			t.Errorf("the model reads %q, the person %q", turn.Content, agent.PlainRecord(turn.Content))
		}
	}
}
