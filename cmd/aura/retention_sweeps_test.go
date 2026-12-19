package main

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/channels/telegram"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/mailalert"
)

// A deployment without a pool registers neither sweep: a bare nil, which the retention
// handler skips, never a store whose queries would dereference a nil pool. With one, each
// builder hands the retention job its store (pgxpool.New opens no connection).
func TestRetentionSweepBuildersNeedAPool(t *testing.T) {
	if sweep := buildTelegramTokenSweep(&chatEnv{}); sweep != nil {
		t.Fatalf("no pool built a token sweep %#v, want a bare nil", sweep)
	}
	if sweep := buildReplayBodySweep(&chatEnv{}); sweep != nil {
		t.Fatalf("no pool built a replay sweep %#v, want a bare nil", sweep)
	}
	pool, err := pgxpool.New(context.Background(), "postgres://unused:unused@127.0.0.1:1/unused")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, ok := buildTelegramTokenSweep(&chatEnv{pool: pool}).(*telegram.Store); !ok {
		t.Fatal("a pool must build the telegram store as the token sweep")
	}
	if _, ok := buildReplayBodySweep(&chatEnv{pool: pool}).(*idempotency.Store); !ok {
		t.Fatal("a pool must build the idempotency store as the replay sweep")
	}
}

// The mail-alert ledger sweep walks the identity roster, so it needs the identity store as well as
// the pool: without either it is a bare nil the retention handler skips.
func TestMailAlertSweepNeedsAPoolAndTheIdentities(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://unused:unused@127.0.0.1:1/unused")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for name, chat := range map[string]*chatEnv{"no pool": {identity: identity.New(pool)}, "no identities": {pool: pool}} {
		if sweep := buildMailAlertSweep(chat); sweep != nil {
			t.Fatalf("%s built a sweep %#v, want a bare nil", name, sweep)
		}
	}
	if _, ok := buildMailAlertSweep(&chatEnv{pool: pool, identity: identity.New(pool)}).(mailalert.LedgerSweep); !ok {
		t.Fatal("a pool and the identities must build the ledger sweep")
	}
}
