package runner

import (
	"context"
	"fmt"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WorkerPauseQueueResolver is the Tx-bound half of resolving a parked
// aura.ingestion_jobs row to its terminal state, declared here (the consumer) so
// internal/runner never imports internal/documents: cmd/aura adapts
// *documents.PostgresIngestionJobStore.ResolveIngestionJobAwaitingInputTx onto it.
// It opens NO transaction of its own -- q is the caller's, so the resolution commits
// or rolls back together with the pause claim. It also queues the worker's failure for its job's
// answer, which is how the person hears of it. False means the row is no longer awaiting_input.
type WorkerPauseQueueResolver interface {
	ResolveAwaitingInputTx(ctx context.Context, q *sqlc.Queries, identityID, jobID, errorMessage string) (bool, error)
}

// PoolWorkerPauseExpirer is the production WorkerPauseExpirer: ExpireWorkerPause runs the parked queue
// row's resolution and the fenced pause claim (askuser.MarkResumedFencedTx, D-12) in ONE
// db.WithIdentityTx, so if the resolution fails the pause is NOT marked expired (D-08). The identity
// comes from the expiry, not the context: the sweep runs on a daemon loop with no caller identity of
// its own.
type PoolWorkerPauseExpirer struct {
	pool  *pgxpool.Pool
	pause *askuser.Store
	queue WorkerPauseQueueResolver
}

// NewPoolWorkerPauseExpirer builds the atomic expirer over the shared pool + concrete
// store. The composition root (cmd/aura/serve_delegation.go) hands it to the sweep.
func NewPoolWorkerPauseExpirer(pool *pgxpool.Pool, pause *askuser.Store, queue WorkerPauseQueueResolver) *PoolWorkerPauseExpirer {
	return &PoolWorkerPauseExpirer{pool: pool, pause: pause, queue: queue}
}

// ExpireWorkerPause resolves the parked row and claims its pause (fenced), in one tx. The row comes
// first, as in a stop (swarm.JobControls), or the two could hold each other. A failed claim (rows==0
// -> askuser.ErrPauseNotFound: the operator answered or stopped it first, or the row vanished) rolls
// the resolution back, and a failed resolution leaves the pause unclaimed, so the next pass retries.
// A resolution matching no row while the claim succeeded is a hard
// error (never silently skipped): a pause claimed exactly once whose row is no longer
// parked is a state Task 1's one-transaction park makes impossible.
func (p *PoolWorkerPauseExpirer) ExpireWorkerPause(ctx context.Context, e WorkerPauseExpiry) error {
	if p == nil || p.pool == nil || p.pause == nil || p.queue == nil {
		return fmt.Errorf("worker pause expirer is not configured")
	}
	return db.WithIdentityTx(ctx, p.pool, e.IdentityID, func(q *sqlc.Queries) error {
		resolved, err := p.queue.ResolveAwaitingInputTx(ctx, q, e.IdentityID, e.JobID, e.ErrorMessage)
		if err != nil {
			return fmt.Errorf("worker pause queue row %s: %w", e.JobID, err)
		}
		if err := p.pause.MarkResumedFencedTx(ctx, q, e.Token, e.Answer, e.ExpectActionID); err != nil {
			return err
		}
		if !resolved {
			return fmt.Errorf("worker pause queue row %s: no longer awaiting_input while its pause %s was still pending", e.JobID, e.Token)
		}
		return nil
	})
}

var _ WorkerPauseExpirer = (*PoolWorkerPauseExpirer)(nil)
