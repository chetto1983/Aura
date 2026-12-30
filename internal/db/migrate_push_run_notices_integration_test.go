//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"
)

// The queue takes a run, and later a background job, beside what is already in it. Down lets the new
// kind go, which an older sweep would read as a pause, and keeps the pauses that wait.
func TestMigratePushNoticeKindsKeepWhatWaits(t *testing.T) {
	for kind, migration := range map[string]string{"run": "push_run_notices", "job": "push_job_notice"} {
		t.Run(kind, func(t *testing.T) { migratesNoticeKind(t, kind, migration) })
	}
}

func migratesNoticeKind(t *testing.T, added, migration string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, appURL := fresh0093Database(t, ctx, "aura_migrate_"+migration)
	migrateToVersion(t, ctx, migrateURL, admin, versionOf(t, migration)-1)
	app, err := Open(ctx, &Config{URL: appURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	queue := func(kind string) error {
		_, err := app.Exec(ctx, `INSERT INTO aura.push_notices (identity_id, kind, ref, due_at, expires_at)
VALUES ($1, $2, gen_random_uuid(), now(), now())`, seededOperatorIdentity, kind)
		return err
	}
	holds := func(when string, waiting, others int) {
		t.Helper()
		gotWaiting := count(t, ctx, app, `SELECT count(*) FROM aura.push_notices WHERE kind = 'waiting'`)
		gotNew := count(t, ctx, app, `SELECT count(*) FROM aura.push_notices WHERE kind = '`+added+`'`)
		if gotWaiting != waiting || gotNew != others {
			t.Errorf("%s the queue holds %d pauses and %d of kind %s, want %d and %d", when, gotWaiting, gotNew, added, waiting, others)
		}
	}
	if err := queue("waiting"); err != nil {
		t.Fatal(err)
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up over a queued pause: %v", err)
	}
	for _, kind := range []string{"waiting", added} {
		if err := queue(kind); err != nil {
			t.Fatalf("a %s notice is refused: %v", kind, err)
		}
	}
	if queue("mail") == nil {
		t.Error("a kind nothing sends was queued")
	}
	holds("after up", 2, 1)

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down over a queued one: %v", err)
	}
	holds("after down", 2, 0)
	if queue(added) == nil {
		t.Errorf("down left the queue open to a %s", added)
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
