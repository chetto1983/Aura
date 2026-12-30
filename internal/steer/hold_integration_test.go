//go:build db_integration

package steer

import (
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// expiresAt is the row's expires_at; NULL reads as the zero pgtype value.
func expiresAt(t *testing.T, pool *pgxpool.Pool, convID, body string) pgtype.Timestamptz {
	t.Helper()
	var at pgtype.Timestamptz
	if err := pool.QueryRow(t.Context(),
		"SELECT expires_at FROM aura.steer_queue WHERE conversation_id = $1 AND body = $2", convID, body,
	).Scan(&at); err != nil {
		t.Fatalf("read expires_at of %q: %v", body, err)
	}
	return at
}

// pastDue moves every row of the conversation's expiry an hour into the past.
func pastDue(t *testing.T, pool *pgxpool.Pool, convID string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(),
		"UPDATE aura.steer_queue SET expires_at = now() - interval '1 hour' WHERE conversation_id = $1 AND expires_at IS NOT NULL", convID,
	); err != nil {
		t.Fatal(err)
	}
}

// insertOpenRecord writes one pending parked call of the conversation, as a park round does.
func insertOpenRecord(t *testing.T, pool *pgxpool.Pool, owner, convID string) {
	t.Helper()
	if err := db.WithIdentityTxRaw(t.Context(), pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `INSERT INTO aura.tool_approvals (identity_id, conversation_id, pause_token,
			assistant_seq, call_index, tool_call_id, tool_name, source, execute_args, execute_fingerprint)
			VALUES ($1, $2, $3, 2, 0, 'G', 'skill_manage', 'gateway', '{}'::jsonb, repeat('a', 64))`,
			owner, convID, uuid.NewString())
		return err
	}); err != nil {
		t.Fatalf("insert open record: %v", err)
	}
}

func traceTurns(t *testing.T, pool *pgxpool.Pool, owner, convID string) int {
	t.Helper()
	var n int
	if err := db.WithIdentityTxRaw(t.Context(), pool, owner, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT count(*) FROM aura.conversation_turns WHERE conversation_id = $1", convID).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// A held row past its original expires_at is neither due for the sweep nor skipped by Drain:
// the steer waits for the parked turn to close.
func TestHeldSteerNeverExpiresUntilReleased(t *testing.T) {
	pool := steerDisposablePool(t)
	_, convID := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384, SteerTTL: time.Hour})
	if err := store.Push(convID, "cockpit", "held steer"); err != nil {
		t.Fatal(err)
	}
	pastDue(t, pool, convID) // unheld, Drain would now skip it and the sweep expire it
	if err := store.Hold(t.Context(), convID); err != nil {
		t.Fatalf("Hold: %v", err)
	}
	if at := expiresAt(t, pool, convID, "held steer"); at.Valid {
		t.Fatalf("held row expires_at = %v, want NULL", at.Time)
	}
	sweeper := NewSweeper(pool, conversations.New(pool, conversations.Config{}))
	if expired, err := sweeper.ExpireDue(t.Context(), time.Now().Add(48*time.Hour), 100); err != nil || expired != 0 {
		t.Fatalf("ExpireDue two days on = %d, %v; want nothing due", expired, err)
	}
	if got := store.Drain(convID); len(got) != 1 || got[0].Text != "held steer" {
		t.Fatalf("Drain = %+v, want the held steer", got)
	}
}

// Release counts the TTL from the release, not from the push.
func TestReleaseRestartsTheTTL(t *testing.T) {
	pool := steerDisposablePool(t)
	_, convID := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384, SteerTTL: time.Hour})
	if err := store.Push(convID, "cockpit", "a steer"); err != nil {
		t.Fatal(err)
	}
	if err := store.Hold(t.Context(), convID); err != nil {
		t.Fatal(err)
	}
	released := time.Now()
	if err := store.Release(t.Context(), convID); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if at := expiresAt(t, pool, convID, "a steer"); !at.Valid || at.Time.Sub(released.Add(time.Hour)).Abs() > time.Minute {
		t.Errorf("expires_at = %v, want an hour from the release", at)
	}
}

// A worker's correction keeps its expiry: its own runner reads it.
func TestHoldLeavesWorkerRowsAlone(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, convID := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384, SteerTTL: time.Hour})
	if err := store.PushWorker(workerSteerContext(t, owner, "hold"), convID, "w1", "run-"+uuid.NewString(), "worker correction"); err != nil {
		t.Fatal(err)
	}
	if err := store.Push(convID, "cockpit", "parent steer"); err != nil {
		t.Fatal(err)
	}
	if err := store.Hold(t.Context(), convID); err != nil {
		t.Fatal(err)
	}
	if at := expiresAt(t, pool, convID, "worker correction"); !at.Valid {
		t.Fatal("Hold cleared a worker row's expiry")
	}
	if at := expiresAt(t, pool, convID, "parent steer"); at.Valid {
		t.Fatalf("parent steer expires_at = %v, want held", at.Time)
	}
}

// A steer pushed with no wake reaches no held site: past its TTL behind a pending record, the
// sweep holds it instead of expiring it, writes no trace, and the steer stays queued.
func TestSweepHoldsADueRowBehindAnOpenRecord(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, convID := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384, SteerTTL: time.Hour})
	if err := store.Push(convID, SourceShell, "late fact"); err != nil {
		t.Fatal(err)
	}
	insertOpenRecord(t, pool, owner, convID)
	pastDue(t, pool, convID)
	before := traceTurns(t, pool, owner, convID)

	sweeper := NewSweeper(pool, conversations.New(pool, conversations.Config{}))
	expired, err := sweeper.ExpireDue(t.Context(), time.Now(), 100)
	if err != nil || expired != 0 {
		t.Fatalf("ExpireDue = %d, %v; want the row held, not expired", expired, err)
	}
	if at := expiresAt(t, pool, convID, "late fact"); at.Valid {
		t.Fatalf("expires_at = %v, want NULL", at.Time)
	}
	if after := traceTurns(t, pool, owner, convID); after != before {
		t.Fatalf("conversation turns %d -> %d, want no expiry trace", before, after)
	}
	if got := store.Drain(convID); len(got) != 1 || got[0].Text != "late fact" {
		t.Fatalf("queued = %+v; want the held steer", got)
	}
}
