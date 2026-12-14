package main

import (
	"context"
	"testing"

	"github.com/chetto1983/aura/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Without the secret Gofer's instance routes are off, so the step could never succeed: it is
// skipped, which needs a nil interface, not a typed nil the saga would call.
func TestMailboxPurgerForIsTrueNilWithoutSecret(t *testing.T) {
	if purger := mailboxPurgerFor(&config.Config{}); purger != nil {
		t.Fatalf("mailboxPurgerFor without a secret = %#v, want a nil interface", purger)
	}
	if purger := mailboxPurgerFor(&config.Config{GoferAdminSecret: "  "}); purger != nil {
		t.Fatalf("mailboxPurgerFor with a blank secret = %#v, want a nil interface", purger)
	}
}

// The pool stays lazy: no test here reaches Postgres.
func TestDeprovisionDepsWiresMailboxes(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://aura@127.0.0.1:1/unused")
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)

	deps := deprovisionDeps(&chatEnv{pool: pool, cfg: &config.Config{GoferAdminSecret: "admin-secret"}})

	if deps.Mailboxes == nil {
		t.Fatal("Mailboxes is nil with the Gofer secret set")
	}
}
