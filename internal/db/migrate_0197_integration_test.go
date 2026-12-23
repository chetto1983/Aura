//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"
)

// 0197 adds the push notices: one per pause, of the one kind that is sent, readable across people
// and gone with their person. Down leaves nothing, over a live row.
func TestMigrate0197AddsPushNoticesAndReverts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, appURL := fresh0093Database(t, ctx, "aura_migrate0197_push_notices")
	migrateToVersion(t, ctx, migrateURL, admin, 197)
	app, err := Open(ctx, &Config{URL: appURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	insert := func(person, kind, ref string) error {
		_, err := app.Exec(ctx, `INSERT INTO aura.push_notices (identity_id, kind, ref, due_at, expires_at)
VALUES ($1, $2, $3, now(), now())`, person, kind, ref)
		return err
	}
	const (
		person = "00000000-0000-0000-0000-0000000000ab"
		pause  = "00000000-0000-0000-0000-0000000000cd"
		other  = "00000000-0000-0000-0000-0000000000ef"
	)
	if _, err := admin.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, 'push-notices', 'user')`, person); err != nil {
		t.Fatal(err)
	}
	if err := insert(person, "waiting", pause); err != nil {
		t.Fatalf("the app role cannot queue a notice: %v", err)
	}
	if insert(person, "waiting", pause) == nil {
		t.Error("one pause has two notices")
	}
	if insert(person, "mail", other) == nil {
		t.Error("a kind nothing sends was queued")
	}
	if n := count(t, ctx, app, `SELECT count(*) FROM aura.push_notices`); n != 1 {
		t.Errorf("the sweep sees %d notices, want 1", n)
	}
	if _, err := admin.Exec(ctx, `DELETE FROM aura.identities WHERE id = $1`, person); err != nil {
		t.Fatalf("a notice keeps its person from being removed: %v", err)
	}
	if n := count(t, ctx, app, `SELECT count(*) FROM aura.push_notices`); n != 0 {
		t.Errorf("%d notices outlived their person", n)
	}
	if err := insert(seededOperatorIdentity, "waiting", pause); err != nil {
		t.Fatal(err)
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if tableExists(t, ctx, admin, "push_notices") {
		t.Error("the table survived the down")
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
