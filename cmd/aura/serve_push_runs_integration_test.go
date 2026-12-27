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

	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/push"
)

// A reminder from the scheduler to the notice, on the real stores: it is queued once its text is in
// the conversation, and reads as its own words in that conversation. When the person deleted it, the
// next one is written in a conversation the task opens, and that is where the notice points, with
// the task gone too. Nothing is told to another person, nor once that conversation is deleted.
func TestAReminderReachesTheNotice(t *testing.T) {
	homes, pool, owner, convID := taskHomes(t)
	ctx := identityctx.WithIdentityID(t.Context(), owner)
	devices, err := push.New(pool, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devices.Save(ctx, owner, push.Device{
		ID: uuid.NewString(), Endpoint: "https://fcm.googleapis.com/fcm/send/" + uuid.NewString(), Origin: "https://aura.example.it",
		P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), Auth: base64.RawURLEncoding.EncodeToString(make([]byte, 16)),
	}, false); err != nil {
		t.Fatal(err)
	}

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

	first := fire()
	if got, want := reads(owner, first), (push.RunNotice{ConversationID: convID, Kind: push.RunReminder, Text: "Chiama Mario"}); got != want {
		t.Errorf("the first reminder reads %+v, want %+v", got, want)
	}
	if got := reads(uuid.NewString(), first); got != (push.RunNotice{}) {
		t.Errorf("another person reads %+v", got)
	}

	if err := homes.store.UpdateStatus(ctx, convID, conversations.StatusDeleted); err != nil {
		t.Fatal(err)
	}
	if got := reads(owner, first); got != (push.RunNotice{}) {
		t.Errorf("with its conversation deleted the reminder reads %+v", got)
	}
	second := fire()
	if _, err := pool.Exec(ctx, `DELETE FROM aura.scheduler_tasks WHERE id = $1`, task.ID); err != nil {
		t.Fatal(err)
	}
	got := reads(owner, second)
	if got.ConversationID == "" || got.ConversationID == convID || got.Text != "Chiama Mario" {
		t.Fatalf("the second reminder reads %+v, want it in a conversation of its own", got)
	}
	turns, err := homes.store.LoadHistory(ctx, got.ConversationID)
	if err != nil || len(turns) != 1 || !strings.Contains(turns[0].Content, "Chiama Mario") {
		t.Errorf("the notice opens a conversation with %+v, %v; want the reminder in it", turns, err)
	}
	if err := homes.store.UpdateStatus(ctx, got.ConversationID, conversations.StatusDeleted); err != nil {
		t.Fatal(err)
	}
	if got := reads(owner, second); got != (push.RunNotice{}) {
		t.Errorf("with that one deleted too it reads %+v", got)
	}
}
