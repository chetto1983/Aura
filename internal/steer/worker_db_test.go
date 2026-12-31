//go:build db_integration

package steer

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func workerSteerContext(t *testing.T, owner, operation string) context.Context {
	t.Helper()
	fp, err := idempotency.FingerprintTyped(map[string]string{"operation": operation})
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := idempotency.WithOperation(identityctx.WithIdentityID(t.Context(), owner), idempotency.Operation{
		Key: idempotency.OperationKey{IdentityID: owner, Scope: idempotency.ScopeHTTPMutation, Key: operation}, Fingerprint: fp,
	})
	if err != nil {
		t.Fatal(err)
	}
	return ctx
}

func TestWorkerSteersStayInTheirExecutionAndPreserveLogicalRetry(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, conv := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 4096})
	runA, runB := "run-"+uuid.NewString(), "run-"+uuid.NewString()
	first := workerSteerContext(t, owner, "one")
	for range 2 {
		if err := store.PushWorker(first, conv, "w1", runA, "first correction"); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.PushWorker(workerSteerContext(t, owner, "two"), conv, "w1", runA, "second correction"); err != nil {
		t.Fatal(err)
	}
	if err := store.PushWorker(workerSteerContext(t, owner, "three"), conv, "w2", runB, "sibling correction"); err != nil {
		t.Fatal(err)
	}
	if err := store.Push(conv, "cockpit", "parent correction"); err != nil {
		t.Fatal(err)
	}
	if got := store.Drain(conv); len(got) != 1 || got[0].Text != "parent correction" {
		t.Fatalf("parent drain crossed worker scope: %+v", got)
	}
	newAttempt, err := store.ForWorker(first, conv, "w1", "run-"+uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	if got := newAttempt.Drain(conv + "-swarm-w1"); len(got) != 0 {
		t.Fatalf("new attempt consumed previous corrections: %+v", got)
	}
	inbox, err := store.ForWorker(first, conv, "w1", runA)
	if err != nil {
		t.Fatal(err)
	}
	if got := inbox.Drain(conv + "-swarm-w2"); len(got) != 0 {
		t.Fatal("mismatched worker session was accepted")
	}
	got := inbox.Drain(conv + "-swarm-w1")
	if len(got) != 2 || got[0].Text != "first correction" || got[1].Text != "second correction" {
		t.Fatalf("FIFO/retry failed: %+v", got)
	}
	if len(inbox.Drain(conv+"-swarm-w1")) != 0 {
		t.Fatal("corrections applied twice")
	}
	sibling, err := store.ForWorker(first, conv, "w2", runB)
	if err != nil {
		t.Fatal(err)
	}
	if got := sibling.Drain(conv + "-swarm-w2"); len(got) != 1 || got[0].Text != "sibling correction" {
		t.Fatalf("sibling lost its correction: %+v", got)
	}
	if got := workerSteerEnds(t, pool, owner, conv, "w1"); !slices.Equal(got, []string{"applied", "applied"}) {
		t.Fatalf("the worker's corrections ended %v, want both applied", got)
	}
	foreign := workerSteerContext(t, uuid.NewString(), "foreign")
	if err := store.PushWorker(foreign, conv, "w1", runA, "foreign correction"); err == nil {
		t.Fatal("foreign owner inserted a correction")
	}
}

// One correction of a job goes to each of its workers, under the one operation that sent it.
func TestACorrectionReachesEachWorkerOfItsOperation(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, conv := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 4096})
	ctx := workerSteerContext(t, owner, "one")
	runs := map[string]string{"w1": "run-" + uuid.NewString(), "w2": "run-" + uuid.NewString()}
	for range 2 { // the call repeated: each worker still reads it once
		for child, run := range runs {
			if err := store.PushWorker(ctx, conv, child, run, "solo sotto i 400 €"); err != nil {
				t.Fatal(err)
			}
		}
	}
	for child, run := range runs {
		inbox, err := store.ForWorker(ctx, conv, child, run)
		if err != nil {
			t.Fatal(err)
		}
		if got := inbox.Drain(conv + "-swarm-" + child); len(got) != 1 || got[0].Text != "solo sotto i 400 €" {
			t.Errorf("%s reads %+v, want the correction once", child, got)
		}
	}
}

func TestWorkerInboxCloseSettlesUnappliedCorrections(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, conv := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 4096})
	run := "run-" + uuid.NewString()
	ctx := workerSteerContext(t, owner, "applied")
	inbox, err := store.ForWorker(ctx, conv, "w1", run)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PushWorker(ctx, conv, "w1", run, "applied"); err != nil {
		t.Fatal(err)
	}
	if len(inbox.Drain(conv+"-swarm-w1")) != 1 {
		t.Fatal("missing correction")
	}
	if err := store.PushWorker(workerSteerContext(t, owner, "late"), conv, "w1", run, "late"); err != nil {
		t.Fatal(err)
	}
	if err := inbox.Close(); err != nil {
		t.Fatal(err)
	}
	if err := inbox.Close(); err != nil {
		t.Fatal(err)
	}
	if got := workerSteerEnds(t, pool, owner, conv, "w1"); !slices.Equal(got, []string{"applied", "worker_run_ended"}) {
		t.Fatalf("the worker's corrections ended %v", got)
	}
	if len(inbox.Drain(conv+"-swarm-w1")) != 0 {
		t.Fatal("closed execution consumed a late correction")
	}
}

// The worker's end knows which changes its model was given, by the name the job keeps them under.
func TestTheInboxKnowsWhichCorrectionsWereRead(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, conv := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 8, MaxBytes: 4096})
	run := "run-" + uuid.NewString()
	read, late := workerSteerContext(t, owner, "a:b"), workerSteerContext(t, owner, "late")
	inbox, err := store.ForWorker(read, conv, "w1", run)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PushWorker(read, conv, "w1", run, "in time"); err != nil {
		t.Fatal(err)
	}
	if got := inbox.Drain(conv + "-swarm-w1"); len(got) != 1 {
		t.Fatalf("drained %+v", got)
	}
	if err := store.PushWorker(late, conv, "w1", run, "too late"); err != nil {
		t.Fatal(err)
	}
	if err := inbox.Close(); err != nil {
		t.Fatal(err)
	}
	want, err := CorrectionID(read, owner)
	if err != nil || want == "" || !slices.Equal(inbox.Read(), []string{want}) {
		t.Fatalf("read %q, %v; want only %q", inbox.Read(), err, want)
	}
}

func TestConcurrentSteerAdmissionCannotExceedConversationCap(t *testing.T) {
	pool := steerDisposablePool(t)
	owner, conv := seedIdentityAndConversation(t, pool)
	store := NewPostgresStore(pool, Config{Max: 3, MaxBytes: 4096})
	contexts := make([]context.Context, 12)
	for i := range contexts {
		contexts[i] = workerSteerContext(t, owner, uuid.NewString())
	}
	run := "run-" + uuid.NewString()
	start := make(chan struct{})
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for _, ctx := range contexts {
		wg.Go(func() {
			<-start
			err := store.PushWorker(ctx, conv, "w1", run, "correction")
			if err == nil {
				accepted.Add(1)
			} else if !errors.Is(err, ErrQueueFull) {
				t.Errorf("unexpected refusal: %v", err)
			}
		})
	}
	close(start)
	wg.Wait()
	if accepted.Load() != 3 {
		t.Fatalf("accepted %d, want exactly cap=3", accepted.Load())
	}
}

// workerSteerEnds says how each of a worker's corrections ended, the first sent first.
func workerSteerEnds(t *testing.T, pool *pgxpool.Pool, owner, conv, child string) []string {
	t.Helper()
	var ends []string
	if err := db.WithIdentityTxRaw(t.Context(), pool, owner, func(tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), `SELECT CASE WHEN drained_at IS NOT NULL THEN 'applied'
			ELSE COALESCE(expiry_reason, 'waits') END FROM aura.steer_queue
			WHERE conversation_id = $1 AND target_worker_id = $2 ORDER BY created_at, id`, conv, child)
		if err != nil {
			return err
		}
		ends, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return ends
}
