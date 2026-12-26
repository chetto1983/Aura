package objectstore

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// changesChannel is the NOTIFY channel Record signals on, with the identity id as payload.
const changesChannel = "aura_object_changes"

// listenRetry is how long Listen waits before it opens its connection again.
const listenRetry = 5 * time.Second

// PgChangeLog appends each change to aura.object_changes under the identity's RLS, and
// notifies aura_object_changes in the same transaction, so a listener wakes only on commit.
//
// Rows are pruned only by that identity's ingest, after a full pass with nothing missing
// (services/ingest/app.py). An identity that is never ingested (deactivated, no embed route,
// no supervisor) keeps about one small row per write until it is purged.
type PgChangeLog struct {
	pool *pgxpool.Pool
}

// NewPgChangeLog records over the daemon's aura_app pool.
func NewPgChangeLog(pool *pgxpool.Pool) *PgChangeLog {
	return &PgChangeLog{pool: pool}
}

// lockIdentityChanges serializes one identity's Records until commit. The ingest reads rows
// after a cursor it moves past each seq it sees; without the lock a seq taken earlier can
// commit after a later one, and the reader that already moved past the later seq never sees
// it. In its own statement before the INSERT, so nextval runs after the wait (worker_steer.sql
// keys its lock the same way).
const lockIdentityChanges = `SELECT pg_advisory_xact_lock(hashtextextended('aura.object_changes:' || $1::text, 0))`

// Record inserts one row and its notification for identityID, whose RLS admits only its own.
func (l *PgChangeLog) Record(ctx context.Context, identityID string, ref ObjectRef, eventName string) error {
	return db.WithIdentityTxRaw(ctx, l.pool, identityID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockIdentityChanges, identityID); err != nil {
			return fmt.Errorf("lock object changes: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO aura.object_changes (identity_id, event_id, event_name, key, queued_at_ms)
			VALUES ($1, $2, $3, $4, $5)`,
			identityID, uuid.NewString(), eventName, ref.Bucket+"/"+ref.Key, time.Now().UnixMilli()); err != nil {
			return fmt.Errorf("record object change: %w", err)
		}
		if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, changesChannel, identityID); err != nil {
			return fmt.Errorf("notify object change: %w", err)
		}
		return nil
	})
}

// MaxSeq is the highest seq recorded for identityID, 0 when it has none, read under its RLS.
// A run that starts after this read covers every row up to it.
func (l *PgChangeLog) MaxSeq(ctx context.Context, identityID string) (int64, error) {
	var seq int64
	err := db.WithIdentityTxRaw(ctx, l.pool, identityID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT coalesce(max(seq), 0) FROM aura.object_changes WHERE identity_id = $1`, identityID).Scan(&seq)
	})
	if err != nil {
		return 0, fmt.Errorf("read object change position: %w", err)
	}
	return seq, nil
}

// Listen calls wake with the identity id of each change notification until ctx ends, and then
// returns ctx's error. A notification is a hint, not a delivery: while the connection is down
// the ones sent are lost, so the caller polls MaxSeq as well. A dropped connection is opened
// again after listenRetry, and each change of failure is logged once.
func (l *PgChangeLog) Listen(ctx context.Context, wake func(identityID string)) error {
	var logged string
	for {
		err := l.listenOnce(ctx, wake, func() { logged = "" })
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err.Error() != logged {
			slog.Warn("object change listener dropped; polling until it is back", "err", err)
			logged = err.Error()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(listenRetry):
		}
	}
}

func (l *PgChangeLog) listenOnce(ctx context.Context, wake func(string), listening func()) error {
	pooled, err := l.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire listener connection: %w", err)
	}
	// A connection that has run LISTEN keeps it for its whole life, so it never goes back.
	conn := pooled.Hijack()
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), listenRetry)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err := conn.Exec(ctx, "LISTEN "+changesChannel); err != nil {
		return fmt.Errorf("listen for object changes: %w", err)
	}
	listening()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return fmt.Errorf("wait for object changes: %w", err)
		}
		wake(n.Payload)
	}
}
