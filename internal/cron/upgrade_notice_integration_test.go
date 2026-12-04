//go:build db_integration

package cron

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// seedUpgraded makes an agent_job as 0166 left it: paused for its consent with an upgraded_paused
// event, on route. Each one has its own owner (consentTaskParams).
func seedUpgraded(t *testing.T, s *Store, pool *pgxpool.Pool, route, goal string) Task {
	t.Helper()
	call := "call-" + uuid.NewString()
	dropTaskAfter(t, pool, call)
	p := consentTaskParams(call)
	p.NotifyRoute = route
	p.Payload = []byte(`{"goal":"[aura-misura] ` + goal + `"}`)
	task, err := s.CreateTask(consentCtx(t), p)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	setTaskState(t, pool, task.ID, "paused", "consent")
	err = db.WithIdentityTx(consentCtx(t), pool, task.IdentityID, func(q *sqlc.Queries) error {
		id, owner := mustUUID(t, task.ID), mustUUID(t, task.IdentityID)
		return q.InsertConsentEvent(consentCtx(t), sqlc.InsertConsentEventParams{
			TaskID: id, IdentityID: owner, Kind: "upgraded_paused", Source: "migration", Actor: "migration",
		})
	})
	if err != nil {
		t.Fatalf("upgraded_paused event: %v", err)
	}
	task, err = s.GetTask(consentCtx(t), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func setTaskState(t *testing.T, pool *pgxpool.Pool, taskID, status, reason string) {
	t.Helper()
	var paused any
	if reason != "" {
		paused = reason
	}
	if _, err := pool.Exec(consentCtx(t), `UPDATE aura.scheduler_tasks SET status = $2, paused_reason = $3 WHERE id = $1`,
		taskID, status, paused); err != nil {
		t.Fatalf("set %s to %s/%s: %v", taskID, status, reason, err)
	}
}

// upgradeNotices reads a task's upgrade_notified events back, in its owner's identity.
func upgradeNotices(t *testing.T, pool *pgxpool.Pool, task Task) []string {
	t.Helper()
	var got []string
	err := db.WithIdentityTxRaw(consentCtx(t), pool, task.IdentityID, func(tx pgx.Tx) error {
		rows, err := tx.Query(consentCtx(t), `SELECT kind || '/' || source || '/' || actor FROM aura.scheduler_task_consent_events
			WHERE task_id = $1 AND kind = 'upgrade_notified'`, task.ID)
		if err != nil {
			return err
		}
		got, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatalf("read notices of %s: %v", task.ID, err)
	}
	return got
}

func noticeDispatch(store *Store, channel *fakeChannelDeliverer) *Dispatch {
	return NewDispatch(nil, DispatchDeps{Store: store, Notifier: &captureNotifier{}, ChannelDeliverer: channel})
}

// pushesFor is the text of each push that reached task's owner, across channels. Each seeded
// task has its own owner, so a task an earlier run left owed in the database does not count.
func pushesFor(task Task, channels ...*fakeChannelDeliverer) []string {
	var texts []string
	for _, channel := range channels {
		for _, call := range channel.calls {
			if call.identityID == task.IdentityID {
				texts = append(texts, call.text)
			}
		}
	}
	return texts
}

// Two tasks the upgrade paused are told once each, and the record makes the next start send
// nothing. Two starts at once tell each task once between them.
func TestTheUpgradeNoticeIsSentOncePerTask(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	first := seedUpgraded(t, s, pool, string(RouteTelegram), "primo")
	second := seedUpgraded(t, s, pool, string(RouteTelegram), "secondo")
	channel := &fakeChannelDeliverer{delivered: true}
	d := noticeDispatch(s, channel)

	if _, err := d.NotifyConsentUpgrade(consentCtx(t)); err != nil {
		t.Fatalf("first start: %v", err)
	}
	for i, task := range []Task{first, second} {
		goal := []string{"primo", "secondo"}[i]
		if got := pushesFor(task, channel); len(got) != 1 || !strings.Contains(got[0], "«[aura-misura] "+goal+"»") {
			t.Fatalf("pushes to %s = %q; want its notice once", task.ID, got)
		}
		if got := upgradeNotices(t, pool, task); len(got) != 1 || got[0] != "upgrade_notified/upgrade/aura" {
			t.Fatalf("notices of %s = %v; want one upgrade_notified/upgrade/aura", task.ID, got)
		}
	}
	if _, err := NewDispatch(nil, DispatchDeps{Store: s, ChannelDeliverer: channel}).NotifyConsentUpgrade(consentCtx(t)); err != nil {
		t.Fatalf("second start: %v", err)
	}
	if len(pushesFor(first, channel)) != 1 || len(pushesFor(second, channel)) != 1 {
		t.Fatalf("a second start pushed again: %+v", channel.calls)
	}

	racing := []Task{seedUpgraded(t, s, pool, string(RouteTelegram), "terzo"), seedUpgraded(t, s, pool, string(RouteTelegram), "quarto")}
	channels := []*fakeChannelDeliverer{{delivered: true}, {delivered: true}}
	ctx := consentCtx(t)
	var wg sync.WaitGroup
	for i, ch := range channels {
		wg.Go(func() {
			if _, err := noticeDispatch(s, ch).NotifyConsentUpgrade(ctx); err != nil {
				t.Errorf("racing start %d: %v", i, err)
			}
		})
	}
	wg.Wait()
	for _, task := range racing {
		if pushed, got := pushesFor(task, channels...), upgradeNotices(t, pool, task); len(pushed) != 1 || len(got) != 1 {
			t.Fatalf("two racing starts pushed %s %d times and recorded %v; want it told once", task.ID, len(pushed), got)
		}
	}
}

// deactivateOwner records task's owner as a deactivated identity.
func deactivateOwner(t *testing.T, pool *pgxpool.Pool, task Task) {
	t.Helper()
	if _, err := pool.Exec(consentCtx(t), `INSERT INTO aura.identities (id, name, kind, deactivated_at)
		VALUES ($1, $2, 'user', now())`, task.IdentityID, "aura-misura-"+task.IdentityID); err != nil {
		t.Fatalf("deactivate the owner of %s: %v", task.ID, err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM aura.identities WHERE id = $1`, task.IdentityID)
	})
}

// A task the operator cancelled, resumed or paused themselves before the notice ran is not told;
// nor is one paused for its consent with no upgrade event, nor one whose owner was deactivated,
// nor one the 'local' sentinel owns, which 0166 paused with no event.
func TestTheUpgradeNoticeSkipsATaskNoLongerPausedForConsent(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	seeded := []Task{
		seedUpgraded(t, s, pool, string(RouteTelegram), "annullato"),
		seedUpgraded(t, s, pool, string(RouteTelegram), "attivo"),
		seedUpgraded(t, s, pool, string(RouteTelegram), "in pausa"),
		consentPausedTask(t, s, pool),
		seedUpgraded(t, s, pool, string(RouteTelegram), "proprietario disattivato"),
	}
	setTaskState(t, pool, seeded[0].ID, "cancelled", "")
	setTaskState(t, pool, seeded[1].ID, "active", "")
	setTaskState(t, pool, seeded[2].ID, "paused", "operator")
	deactivateOwner(t, pool, seeded[4])
	local := uuid.NewString()
	if _, err := pool.Exec(consentCtx(t), `INSERT INTO aura.scheduler_tasks
		(id, kind, schedule_kind, every_minutes, tz, payload, status, paused_reason, next_run_at, notify_route, identity_id)
		VALUES ($1, 'agent_job', 'every', 60, 'UTC', '{"goal":"[aura-misura] local"}', 'paused', 'consent', now(), 'telegram', 'local')`,
		local); err != nil {
		t.Fatalf("seed the local task: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM aura.scheduler_tasks WHERE id = $1`, local)
	})

	channel := &fakeChannelDeliverer{delivered: true}
	notifier := &captureNotifier{}
	d := NewDispatch(nil, DispatchDeps{Store: s, Notifier: notifier, ChannelDeliverer: channel})
	if _, err := d.NotifyConsentUpgrade(consentCtx(t)); err != nil {
		t.Fatalf("notify: %v", err)
	}
	for _, task := range append(seeded, Task{ID: local, IdentityID: "local"}) {
		if pushed := pushesFor(task, channel); len(pushed) != 0 {
			t.Fatalf("task %s was told: %q", task.ID, pushed)
		}
	}
	for _, task := range seeded {
		if got := upgradeNotices(t, pool, task); len(got) != 0 {
			t.Fatalf("task %s recorded %v; want no notice owed", task.ID, got)
		}
	}
	for i, owner := range notifier.identities {
		if owner == "local" || strings.Contains(notifier.texts[i], "[aura-misura] local") {
			t.Fatalf("the notifier told the local task: %q", notifier.texts[i])
		}
	}
}

// A notice no push reached, for a reason that may pass, is not recorded and queues nothing: it
// stays owed, and the retry sends it. A route-none task is recorded with nothing sent.
func TestAFailedUpgradeNoticeStaysOwed(t *testing.T) {
	pool := migratedPool(t)
	s := New(pool)
	phone := seedUpgraded(t, s, pool, string(RouteTelegram), "sul telefono")
	silent := seedUpgraded(t, s, pool, string(RouteNone), "silenzioso")
	channel := &fakeChannelDeliverer{err: errors.New("telegram is down")}
	d := noticeDispatch(s, channel)

	if _, err := d.NotifyConsentUpgrade(consentCtx(t)); err == nil || !strings.Contains(err.Error(), phone.ID) {
		t.Fatalf("first start: %v; want the phone's failure", err)
	}
	if got := upgradeNotices(t, pool, phone); len(got) != 0 {
		t.Fatalf("a failed notice was recorded: %v", got)
	}
	if got := upgradeNotices(t, pool, silent); len(got) != 1 {
		t.Fatalf("route none notices = %v; want one", got)
	}
	var queued int
	if err := pool.QueryRow(consentCtx(t), `SELECT count(*) FROM aura.pending_notifications WHERE identity_id = $1`,
		phone.IdentityID).Scan(&queued); err != nil || queued != 0 {
		t.Fatalf("queued notifications = %d, %v; want none", queued, err)
	}

	channel.err, channel.delivered = nil, true
	if _, err := d.NotifyConsentUpgrade(consentCtx(t)); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if pushed := pushesFor(phone, channel); len(pushed) != 2 || len(upgradeNotices(t, pool, phone)) != 1 {
		t.Fatalf("pushes to the phone %d with notices %v; want the failed one, then one recorded", len(pushed), upgradeNotices(t, pool, phone))
	}
	if pushed := pushesFor(silent, channel); len(pushed) != 0 {
		t.Fatalf("route none pushed %q", pushed)
	}
}

// 0170 admits the new kind and its down takes the kind and its events away, through the log's
// append-only trigger; up again admits it again.
func TestTheUpgradeNotifiedKindMigratesBothWays(t *testing.T) {
	migrateURL := disposableMigrateURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	positionDisposableMigration(t, ctx, migrateURL, 169)
	pool, err := db.Open(ctx, &db.Config{URL: migrateURL})
	if err != nil {
		t.Fatalf("open disposable database: %v", err)
	}
	defer pool.Close()
	task, owner := uuid.NewString(), uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.scheduler_tasks
		(id, kind, schedule_kind, every_minutes, tz, payload, status, paused_reason, next_run_at, notify_route, identity_id)
		VALUES ($1, 'agent_job', 'every', 60, 'UTC', '{}', 'paused', 'consent', now(), 'none', $2)`, task, owner); err != nil {
		t.Fatal(err)
	}
	insert := func(kind string) error {
		_, err := pool.Exec(ctx, `INSERT INTO aura.scheduler_task_consent_events (task_id, identity_id, kind, source, actor)
			VALUES ($1, $2, $3, 'upgrade', 'aura')`, task, owner, kind)
		return err
	}
	count := func(kind string) (n int) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM aura.scheduler_task_consent_events WHERE task_id = $1 AND kind = $2`,
			task, kind).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := insert("upgrade_notified"); err == nil {
		t.Fatal("0169 admits upgrade_notified")
	}
	if err := insert("upgraded_paused"); err != nil {
		t.Fatal(err)
	}

	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("apply 0170: %v", err)
	}
	if err := insert("upgrade_notified"); err != nil {
		t.Fatalf("0170 refuses upgrade_notified: %v", err)
	}
	if err := db.MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("revert 0170 with a notice recorded: %v", err)
	}
	if count("upgrade_notified") != 0 || count("upgraded_paused") != 1 {
		t.Fatalf("after the down: %d notices, %d pauses; want 0 and 1", count("upgrade_notified"), count("upgraded_paused"))
	}
	if insert("upgrade_notified") == nil {
		t.Fatal("0170's down left upgrade_notified in the CHECK")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM aura.scheduler_task_consent_events WHERE task_id = $1`, task); err == nil {
		t.Fatal("0170's down left the append-only trigger disabled")
	}
	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("re-apply 0170: %v", err)
	}
	if err := insert("upgrade_notified"); err != nil {
		t.Fatalf("re-applied 0170 refuses upgrade_notified: %v", err)
	}
}
