//go:build db_integration

package documents

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func batchTestRequests(identityID, keyPrefix string) []CreateIngestionJobRequest {
	return []CreateIngestionJobRequest{
		{IdentityID: identityID, JobType: delegationJobType, Status: "queued", IdempotencyKey: keyPrefix + "-1", MaxAttempts: 3, Payload: map[string]any{"goal": "one", "fanout_key": keyPrefix}},
		{IdentityID: identityID, JobType: delegationJobType, Status: "queued", IdempotencyKey: keyPrefix + "-2", MaxAttempts: 3, Payload: map[string]any{"goal": "two", "fanout_key": keyPrefix}},
		{IdentityID: identityID, JobType: delegationJobType, Status: "queued", IdempotencyKey: keyPrefix + "-3", MaxAttempts: 3, Payload: map[string]any{"goal": "three", "fanout_key": keyPrefix}},
	}
}

func countBatchTestRows(t *testing.T, ctx context.Context, store *PostgresIngestionJobStore, identityID, keyPrefix string) int {
	t.Helper()
	var count int
	err := db.WithIdentityTxRaw(ctx, store.pool, identityID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT count(*) FROM aura.ingestion_jobs WHERE identity_id = $1::uuid AND idempotency_key LIKE $2`,
			identityID, keyPrefix+"-%").Scan(&count)
	})
	if err != nil {
		t.Fatalf("count batch rows: %v", err)
	}
	return count
}

func TestCreateBatchRollsBackAllRowsOnMiddleInsertFailure(t *testing.T) {
	pool := pipelineDisposablePool(t)
	ctx := context.Background()
	identityID := seedDocumentTestIdentity(t, ctx, pool)
	store := NewPostgresIngestionJobStore(pool)
	keyPrefix := "batch-rollback-" + uuid.NewString()
	reqs := batchTestRequests(identityID, keyPrefix)
	reqs[1].Status = "invalid-status"

	if _, err := store.CreateBatch(ctx, reqs); err == nil {
		t.Fatal("CreateBatch with invalid middle row = nil error, want database constraint failure")
	}
	if got := countBatchTestRows(t, ctx, store, identityID, keyPrefix); got != 0 {
		t.Fatalf("rows after middle insert failure = %d, want 0", got)
	}
}

func TestCreateBatchIsSuccessfulAndIdempotent(t *testing.T) {
	pool := pipelineDisposablePool(t)
	ctx := context.Background()
	identityID := seedDocumentTestIdentity(t, ctx, pool)
	store := NewPostgresIngestionJobStore(pool)
	keyPrefix := "batch-idempotent-" + uuid.NewString()
	reqs := batchTestRequests(identityID, keyPrefix)

	first, err := store.CreateBatch(ctx, reqs)
	if err != nil {
		t.Fatalf("first CreateBatch: %v", err)
	}
	second, err := store.CreateBatch(ctx, reqs)
	if err != nil {
		t.Fatalf("second CreateBatch: %v", err)
	}
	if len(first) != len(reqs) || len(second) != len(reqs) {
		t.Fatalf("batch lengths = %d, %d, want %d", len(first), len(second), len(reqs))
	}
	for i := range first {
		if first[i].ID != second[i].ID {
			t.Fatalf("request %d IDs = %q, %q, want the same row on retry", i, first[i].ID, second[i].ID)
		}
	}
	if got := countBatchTestRows(t, ctx, store, identityID, keyPrefix); got != len(reqs) {
		t.Fatalf("rows after idempotent retry = %d, want %d", got, len(reqs))
	}
}

// A batch notifies its identity on commit, once, and a batch that rolls back notifies nothing.
func TestCreateBatchNotifiesItsIdentityOnCommit(t *testing.T) {
	pool := pipelineDisposablePool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	identityID := seedDocumentTestIdentity(t, ctx, pool)
	store := NewPostgresIngestionJobStore(pool)
	woken := make(chan string, 8)
	ready := make(chan struct{})
	listenCtx, stop := context.WithCancel(ctx)
	stopped := make(chan error, 1)
	go func() {
		stopped <- db.Listen(listenCtx, pool, []string{IngestionJobsChannel}, func() { close(ready) }, func(channel, payload string) {
			if channel == IngestionJobsChannel {
				woken <- payload
			}
		})
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("the listener never listened")
	}
	failing := batchTestRequests(identityID, "notify-rollback-"+uuid.NewString())
	failing[1].Status = "invalid-status"
	if _, err := store.CreateBatch(ctx, failing); err == nil {
		t.Fatal("CreateBatch with an invalid row committed")
	}
	if _, err := store.CreateBatch(ctx, batchTestRequests(identityID, "notify-"+uuid.NewString())); err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}
	select {
	case got := <-woken:
		if got != identityID {
			t.Fatalf("notified %q, want the batch's identity %q", got, identityID)
		}
	case <-ctx.Done():
		t.Fatal("no notification within the deadline")
	}
	select {
	case extra := <-woken:
		t.Fatalf("a three-row batch notified twice, or the rolled-back one notified: %q", extra)
	case <-time.After(500 * time.Millisecond):
	}
	stop()
	if err := <-stopped; !errors.Is(err, context.Canceled) {
		t.Fatalf("Listen returned %v, want context.Canceled", err)
	}
}
