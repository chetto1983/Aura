//go:build db_integration

package cron

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/db"
)

// A notice deferred by quiet hours keeps its buttons in Postgres, so a process that restarts before
// the window ends still delivers them: Go → jsonb → Go, accents and markup included. A notice that
// offers none keeps NULL, never JSON null.
func TestOfferedButtonsSurviveARestart(t *testing.T) {
	pool := migratedPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s := New(pool)
	identityID := uuid.NewString()
	params := mailAlertParams(t, identityID)
	params.NotifyRoute, params.TelegramRecipients = string(RouteTelegram), []int64{7}
	task, err := s.CreateTask(ctx, params)
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	t.Cleanup(func() { cleanupTask(t, pool, task.ID) })
	run, err := s.InsertRun(ctx, task.ID, 0)
	if err != nil {
		t.Fatalf("InsertRun: %v", err)
	}
	buttons := []NoticeButton{
		{Text: "Sì, è utile «<b>&</b>»", Data: "ma|9223372036854775807|y"},
		{Text: "Non utile — perché", Data: "ma|9223372036854775807|n"},
	}
	h := &offeringHandler{meta: HandlerMeta{Kind: KindMailAlert}, summary: "inbox=1",
		notice: "📬 Gmail · Zoë — Perché", buttons: buttons}
	deferring := NewDispatch(map[TaskKind]Handler{KindMailAlert: h}, DispatchDeps{
		Store: s, Notifier: &captureNotifier{}, ChannelDeliverer: &buttonChannel{}, ButtonDeliverer: &buttonChannel{},
		QuietHours: func(string, string) bool { return true },
	})
	live, err := s.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if err := deferring.Dispatch(ctx, live, &Claim{RunID: run.ID}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	var kind string
	if err := pool.QueryRow(ctx, `SELECT jsonb_typeof(buttons) FROM aura.pending_notifications WHERE run_id = $1`, run.ID).Scan(&kind); err != nil || kind != "array" {
		t.Fatalf("the deferred row keeps %q, %v; want a jsonb array", kind, err)
	}

	plain, err := s.InsertPendingNotification(ctx, InsertPendingNotificationParams{
		RunID: run.ID, NotifyRoute: string(RouteTelegram), Body: "no buttons", IdentityID: identityID, TelegramUserID: 7,
	})
	if err != nil {
		t.Fatalf("insert a notice with no buttons: %v", err)
	}
	var isNull bool
	if err := pool.QueryRow(ctx, `SELECT buttons IS NULL FROM aura.pending_notifications WHERE id = $1`, plain.ID).Scan(&isNull); err != nil || !isNull {
		t.Fatalf("a notice with no buttons keeps NULL: %v, %v", isNull, err)
	}

	if _, err := pool.Exec(ctx, `UPDATE aura.pending_notifications SET notify_after = now() - interval '1 second' WHERE run_id = $1`, run.ID); err != nil {
		t.Fatalf("make the rows due: %v", err)
	}
	channel := &buttonChannel{}
	restarted := NewDispatch(nil, DispatchDeps{Store: s, Notifier: &captureNotifier{}, ChannelDeliverer: channel, ButtonDeliverer: channel})
	if err := restarted.sweepNotifications(ctx); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if got, want := slices.Sorted(slices.Values(channel.calls)), []string{"buttons 7", "text 7"}; !slices.Equal(got, want) {
		t.Fatalf("sweep pushes %v, want %v", got, want)
	}
	if !slices.Equal(channel.offered[0], buttons) {
		t.Fatalf("buttons came back as %+v, want %+v", channel.offered[0], buttons)
	}
}

// 0179 adds columns and a verdict, so it reverts and re-applies over a ledger row, a capped alert
// included: the capped alert reads as capped again, and every row gets its ref back.
func TestTheMailAlertAnswerColumnsMigrateBothWays(t *testing.T) {
	migrateURL := disposableMigrateURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	positionDisposableMigration(t, ctx, migrateURL, 179)
	pool, err := db.Open(ctx, &db.Config{URL: migrateURL})
	if err != nil {
		t.Fatalf("open disposable database: %v", err)
	}
	defer pool.Close()
	owner := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, 'answers', 'user')`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO aura.mail_alert_ledger (identity_id, account, message_id, received_at, verdict, feedback)
		VALUES ($1, 'a', 'capped', now(), 'baseline_cap_alerted', 'useful'), ($1, 'a', 'quiet', now(), 'quiet', NULL)`, owner); err != nil {
		t.Fatalf("ledger rows under 0179: %v", err)
	}
	if err := db.MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("revert 0179: %v", err)
	}
	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("re-apply 0179: %v", err)
	}
	var verdict string
	var ref int64
	if err := pool.QueryRow(ctx, `SELECT verdict, ref FROM aura.mail_alert_ledger WHERE identity_id = $1 AND message_id = 'capped'`, owner).Scan(&verdict, &ref); err != nil {
		t.Fatal(err)
	}
	var refs int
	if err := pool.QueryRow(ctx, `SELECT count(DISTINCT ref) FROM aura.mail_alert_ledger WHERE identity_id = $1`, owner).Scan(&refs); err != nil {
		t.Fatal(err)
	}
	if verdict != "baseline_cap" || ref <= 0 || refs != 2 {
		t.Fatalf("after 0179 both ways: verdict %q, ref %d, distinct refs %d", verdict, ref, refs)
	}
}
