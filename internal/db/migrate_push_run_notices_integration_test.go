//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"
)

// The queue takes a run beside a pause, over the notices already in it. Down lets the runs go, which
// an older sweep would read as pauses, and keeps what waits.
func TestMigratePushRunNoticesKeepsWhatWaits(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, appURL := fresh0093Database(t, ctx, "aura_migrate_push_run_notices")
	migrateToVersion(t, ctx, migrateURL, admin, versionOf(t, "push_run_notices")-1)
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
	holds := func(when string, waiting, runs int) {
		t.Helper()
		gotWaiting := count(t, ctx, app, `SELECT count(*) FROM aura.push_notices WHERE kind = 'waiting'`)
		gotRuns := count(t, ctx, app, `SELECT count(*) FROM aura.push_notices WHERE kind = 'run'`)
		if gotWaiting != waiting || gotRuns != runs {
			t.Errorf("%s the queue holds %d pauses and %d runs, want %d and %d", when, gotWaiting, gotRuns, waiting, runs)
		}
	}
	if err := queue("waiting"); err != nil {
		t.Fatal(err)
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up over a queued pause: %v", err)
	}
	for _, kind := range []string{"waiting", "run"} {
		if err := queue(kind); err != nil {
			t.Fatalf("a %s notice is refused: %v", kind, err)
		}
	}
	if queue("mail") == nil {
		t.Error("a kind nothing sends was queued")
	}
	holds("after up", 2, 1)

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down over a queued run: %v", err)
	}
	holds("after down", 2, 0)
	if queue("run") == nil {
		t.Error("down left the queue open to a run")
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
