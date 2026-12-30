//go:build db_integration

package steer

import (
	"sync"
	"testing"
	"time"

	"go.uber.org/goleak"
)

// TestPostgresSteerQueuePushDrainRoundTrip proves the shipped Push/Drain contract
// against a REAL Postgres connection: FIFO order, Source round-trip (T-51-06),
// consume-once (a second Drain returns empty).
func TestPostgresSteerQueuePushDrainRoundTrip(t *testing.T) {
	pool := steerDisposablePool(t)
	_, convID := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384})

	for _, text := range []string{"first", "second", "third"} {
		if err := store.Push(convID, "cockpit", text); err != nil {
			t.Fatalf("Push(%q): %v", text, err)
		}
	}
	got := store.Drain(convID)
	if len(got) != 3 {
		t.Fatalf("Drain len = %d, want 3: %+v", len(got), got)
	}
	want := []string{"first", "second", "third"}
	for i, w := range want {
		if got[i].Text != w {
			t.Errorf("got[%d].Text = %q, want %q (FIFO order)", i, got[i].Text, w)
		}
	}
	if got[0].Source != "cockpit" {
		t.Errorf("Source = %q, want %q (T-51-06 round-trip)", got[0].Source, "cockpit")
	}
	if got[0].ID == "" {
		t.Error("ID must not be empty")
	}
	if again := store.Drain(convID); len(again) != 0 {
		t.Errorf("second Drain len = %d, want 0 (consume-once)", len(again))
	}
}

// TestPostgresSteerQueueWorkerSourceRoundTrips pins T-51-06: a row pushed with
// steer.SourceWorker round-trips with that EXACT source, never defaulted — the
// envelope drainSteer picks (markSteer, internal/agent/llm_agent_steer.go) depends on
// this surviving Push -> storage -> Drain unchanged.
func TestPostgresSteerQueueWorkerSourceRoundTrips(t *testing.T) {
	pool := steerDisposablePool(t)
	_, convID := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384})

	if err := store.Push(convID, SourceWorker, "worker report"); err != nil {
		t.Fatalf("Push: %v", err)
	}
	got := store.Drain(convID)
	if len(got) != 1 || got[0].Source != SourceWorker {
		t.Fatalf("Drain = %+v, want exactly one message with Source %q", got, SourceWorker)
	}
}

// TestPostgresSteerQueueRespectsMaxCap preserves the deleted in-memory Inbox's exact
// per-conversation cap semantic (Config.Max) — moved here
// from cmd/aura/chat_boot_test.go because a successful Push now requires a real
// connection.
func TestPostgresSteerQueueRespectsMaxCap(t *testing.T) {
	pool := steerDisposablePool(t)
	_, convID := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 3, MaxBytes: 64})

	for i := range 3 {
		if err := store.Push(convID, "cockpit", "msg"); err != nil {
			t.Fatalf("push %d/3: %v", i+1, err)
		}
	}
	if err := store.Push(convID, "cockpit", "one too many"); err != ErrQueueFull {
		t.Fatalf("Push past Max = %v, want ErrQueueFull", err)
	}
	if got := store.Drain(convID); len(got) != 3 {
		t.Fatalf("Drain after a refused push = %d, want it to still hold exactly 3", len(got))
	}
}

// TestPostgresSteerQueuePushUnknownConversation proves Push refuses (not silently
// no-ops) when conv has no resolvable owner via aura.conversation_owner() — the
// disambiguation probe's "wiring error" branch.
func TestPostgresSteerQueuePushUnknownConversation(t *testing.T) {
	pool := steerDisposablePool(t)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384})

	unknown := "00000000-0000-0000-0000-000000000000"
	if err := store.Push(unknown, "cockpit", "hi"); err == nil {
		t.Fatal("Push against an unresolvable conversation = nil, want an error")
	}
}

// TestPostgresSteerQueueCrossIdentityInvisible pins T-51-07: a row whose identity_id
// does not match conv's TRUE owner (inserted directly, bypassing Push, to simulate a
// hypothetical data-corruption or future-bug scenario) is never returned by Drain —
// the defense-in-depth identity_id = owner check inside DrainSteerRows.
func TestPostgresSteerQueueCrossIdentityInvisible(t *testing.T) {
	pool := steerDisposablePool(t)
	_, convID := seedIdentityAndConversation(t, pool)
	foreignIdentityID, _ := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384})

	if err := store.Push(convID, "cockpit", "legit"); err != nil {
		t.Fatalf("Push (legit): %v", err)
	}
	// Insert a foreign-identity row directly against the SAME conversation_id,
	// bypassing Push's own owner derivation, to simulate the class of bug the
	// defense-in-depth check exists to catch.
	if _, err := pool.Exec(t.Context(),
		"INSERT INTO aura.steer_queue (identity_id, conversation_id, kind, source, body) VALUES ($1, $2, 'steer', 'cockpit', 'foreign')",
		foreignIdentityID, convID,
	); err != nil {
		t.Fatalf("seed foreign-identity row: %v", err)
	}

	got := store.Drain(convID)
	if len(got) != 1 || got[0].Text != "legit" {
		t.Fatalf("Drain = %+v, want exactly the ONE legit-identity row, foreign row excluded", got)
	}
}

// TestPostgresSteerQueueConcurrentDrainDisjoint proves two concurrent Drain calls for
// the same conversation never return the same row twice (the FOR UPDATE serialization
// in DrainSteerRows).
func TestPostgresSteerQueueConcurrentDrainDisjoint(t *testing.T) {
	// defer, NOT t.Cleanup, for the pool close: t.Cleanup callbacks (including
	// steerDisposablePool's own pool.Close()) run AFTER every defer in this test
	// function has already executed, so relying on that alone would let
	// goleak.VerifyNone observe pgxpool's still-running backgroundHealthCheck
	// goroutines. This local defer, registered AFTER goleak's, runs BEFORE it
	// (LIFO); pool.Close() is idempotent (sync.Once-guarded) so the later
	// t.Cleanup close is a safe no-op. Same gotcha documented in
	// internal/conversations/sweeper_test.go.
	//
	// IgnoreAnyFunction for backgroundHealthCheck covers the ONE pool this helper
	// cannot close early: steerDisposablePool's internal `root` connection, held open
	// specifically so t.Cleanup can DROP DATABASE after every other test using the
	// helper has finished with it. pgxpool.Close() closes closeChan synchronously but
	// does not wait for the goroutine's own select to observe it and return (read
	// pgxpool/pool.go:456-461 vs 489-502) -- a real async-shutdown race in the
	// dependency, not a leak in this package's code. Same precedented pattern as
	// cmd/aura/main_test.go's own IgnoreAnyFunction allowlist.
	defer goleak.VerifyNone(t, goleak.IgnoreAnyFunction("github.com/jackc/pgx/v5/pgxpool.(*Pool).backgroundHealthCheck"))
	pool := steerDisposablePool(t)
	defer pool.Close()
	_, convID := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 100, MaxBytes: 64})

	const n = 20
	for i := range n {
		if err := store.Push(convID, "cockpit", "msg"); err != nil {
			t.Fatalf("push %d/%d: %v", i+1, n, err)
		}
	}

	var mu sync.Mutex
	var drained []Message
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			got := store.Drain(convID)
			mu.Lock()
			drained = append(drained, got...)
			mu.Unlock()
		})
	}
	wg.Wait()

	if len(drained) != n {
		t.Fatalf("drained %d messages across 4 concurrent Drain calls, want %d (lost or duplicated)", len(drained), n)
	}
	seen := make(map[string]bool, n)
	for _, m := range drained {
		if seen[m.ID] {
			t.Fatalf("row %s drained more than once — concurrent Drain calls were not disjoint", m.ID)
		}
		seen[m.ID] = true
	}
}

// TestSteerExpiryComesFromItsTTL pins that a steer's expires_at is its configured TTL.
func TestSteerExpiryComesFromItsTTL(t *testing.T) {
	pool := steerDisposablePool(t)
	_, convID := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384, SteerTTL: 5 * time.Minute})
	before := time.Now()
	if err := store.Push(convID, "cockpit", "steer row"); err != nil {
		t.Fatalf("Push: %v", err)
	}
	var expires time.Time
	if err := pool.QueryRow(t.Context(), "SELECT expires_at FROM aura.steer_queue WHERE conversation_id = $1", convID).Scan(&expires); err != nil {
		t.Fatalf("query: %v", err)
	}
	if delta := expires.Sub(before); delta < 4*time.Minute || delta > 6*time.Minute {
		t.Errorf("steer expires_at delta = %v, want ~5m", delta)
	}
}

// TestQueueTTLDisabledByNonPositiveValue pins the AURA_ASKUSER_PAUSE_TTL_SEC
// precedent: a <=0 TTL leaves expires_at NULL (never expires), not a silent
// fall-through to some default duration.
func TestQueueTTLDisabledByNonPositiveValue(t *testing.T) {
	pool := steerDisposablePool(t)
	_, convID := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384, SteerTTL: 0})

	if err := store.Push(convID, "cockpit", "never expires"); err != nil {
		t.Fatalf("Push: %v", err)
	}
	var expiresAtValid bool
	if err := pool.QueryRow(t.Context(),
		"SELECT expires_at IS NOT NULL FROM aura.steer_queue WHERE conversation_id = $1", convID,
	).Scan(&expiresAtValid); err != nil {
		t.Fatalf("query: %v", err)
	}
	if expiresAtValid {
		t.Error("expires_at is set for a <=0 TTL, want NULL (never expires)")
	}
}

// TestPostgresSteerQueueLazyExpiryOnRead proves a row past its own expires_at is
// excluded by Drain even before the sweeper runs.
func TestPostgresSteerQueueLazyExpiryOnRead(t *testing.T) {
	pool := steerDisposablePool(t)
	_, convID := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 16384})

	if err := store.Push(convID, "cockpit", "already stale"); err != nil {
		t.Fatalf("Push: %v", err)
	}
	if _, err := pool.Exec(t.Context(),
		"UPDATE aura.steer_queue SET expires_at = now() - interval '1 hour' WHERE conversation_id = $1", convID,
	); err != nil {
		t.Fatalf("backdate expires_at: %v", err)
	}
	if got := store.Drain(convID); len(got) != 0 {
		t.Fatalf("Drain returned %d rows past expires_at, want 0 (lazy expiry on read)", len(got))
	}
}
