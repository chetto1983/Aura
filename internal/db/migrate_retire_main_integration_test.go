//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Retiring local onto a person who has a main chat of their own keeps that one as the main chat
// and moves local's as an ordinary chat; onto a person with none, local's main chat stays main.
func TestMigrateRetireKeepsOneMainChat(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	version := versionOf(t, "retire_keeps_one_main")
	for _, c := range []struct {
		name, database, wantKind string
		targetHasMain            bool
	}{
		{"the person has a main chat", "aura_migrate_retire_two_mains", "chat", true},
		{"the person has none", "aura_migrate_retire_one_main", "main", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			admin, migrateURL, appURL := fresh0093Database(t, ctx, c.database)
			migrateToVersion(t, ctx, migrateURL, admin, version)
			var local string
			if err := admin.QueryRow(ctx, `SELECT id::text FROM aura.identities WHERE name = 'local' AND kind = 'system'`).Scan(&local); err != nil {
				t.Fatalf("read the seeded local identity: %v", err)
			}
			person := uuid.NewString()
			if _, err := admin.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, 'person', 'user')`, person); err != nil {
				t.Fatalf("seed a person: %v", err)
			}
			main := func(owner string) string {
				id := uuid.NewString()
				if _, err := admin.Exec(ctx, `INSERT INTO aura.conversations (id, identity_id, kind) VALUES ($1, $2, 'main')`, id, owner); err != nil {
					t.Fatalf("seed a main chat: %v", err)
				}
				return id
			}
			moved := main(local)
			own := ""
			if c.targetHasMain {
				own = main(person)
			}
			app, err := Open(ctx, &Config{URL: appURL})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(app.Close)
			if _, err := app.Exec(ctx, `SELECT aura.retire_legacy_local_rows($1)`, person); err != nil {
				t.Fatalf("retire local: %v", err)
			}
			var owner, kind string
			if err := admin.QueryRow(ctx, `SELECT identity_id::text, kind FROM aura.conversations WHERE id = $1`, moved).Scan(&owner, &kind); err != nil {
				t.Fatal(err)
			}
			if owner != person || kind != c.wantKind {
				t.Errorf("local's main chat: owner %s kind %s, want %s %s", owner, kind, person, c.wantKind)
			}
			if own != "" {
				if n := count(t, ctx, admin, `SELECT count(*) FROM aura.conversations WHERE id = $1 AND kind = 'main'`, own); n != 1 {
					t.Error("the person's own main chat is no longer the main one")
				}
			}
		})
	}
}
