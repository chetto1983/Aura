//go:build db_integration

package cron

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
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
	params := followSweepParams(t, identityID)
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
		{Text: "Sì, è finita «<b>&</b>»", Data: "mf|9223372036854775807|n"},
		{Text: "Più tardi — perché", Data: "mf|9223372036854775807|r"},
	}
	h := &offeringHandler{meta: HandlerMeta{Kind: KindMailFollow}, summary: "open=1",
		notice: "«Perché»: ha scritto Zoë.", buttons: buttons}
	deferring := NewDispatch(map[TaskKind]Handler{KindMailFollow: h}, DispatchDeps{
		Store: s, Notifier: &captureNotifier{}, ChannelDeliverer: &buttonChannel{}, ButtonDeliverer: &buttonChannel{},
		QuietHoursEnd: alwaysQuiet,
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
