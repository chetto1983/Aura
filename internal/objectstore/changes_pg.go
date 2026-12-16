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
type PgChangeLog struct {
	pool *pgxpool.Pool
}

// NewPgChangeLog records over the daemon's aura_app pool.
func NewPgChangeLog(pool *pgxpool.Pool) *PgChangeLog {
	return &PgChangeLog{pool: pool}
}

// Record inserts one row and its notification for identityID, whose RLS admits only its own.
func (l *PgChangeLog) Record(ctx context.Context, identityID string, ref ObjectRef, eventName string) error {
	return db.WithIdentityTxRaw(ctx, l.pool, identityID, func(tx pgx.Tx) error {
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
