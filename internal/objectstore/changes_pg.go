package objectstore

import (
	"context"
	"fmt"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PgChangeLog appends each change to aura.object_changes under the identity's RLS, and
// notifies aura_object_changes in the same transaction, so a listener wakes only on commit.
//
// Rows are pruned only by that identity's ingest, after a full pass (services/ingest/app.py).
// An identity without a running ingest (deactivated, no embed route, no supervisor) keeps
// about one small row per write until it is purged.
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
		if _, err := tx.Exec(ctx, `SELECT pg_notify('aura_object_changes', $1)`, identityID); err != nil {
			return fmt.Errorf("notify object change: %w", err)
		}
		return nil
	})
}
