package cron

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// QuietWindow reads the person's "Non disturbare" under their own RLS scope; ok=false when they
// set none.
func (s *Store) QuietWindow(ctx context.Context, identityID string) (QuietWindow, bool, error) {
	id, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return QuietWindow{}, false, err
	}
	var window QuietWindow
	var ok bool
	err = db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		row, err := q.GetIdentityQuietHours(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		window, ok = QuietWindow{Start: int(row.StartMin), End: int(row.EndMin)}, true
		return nil
	})
	return window, ok, err
}

// SetQuietWindow keeps the person's window; nil turns their quiet hours off.
func (s *Store) SetQuietWindow(ctx context.Context, identityID string, window *QuietWindow) error {
	id, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return err
	}
	return db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		if window == nil {
			return q.DeleteIdentityQuietHours(ctx, id)
		}
		return q.SetIdentityQuietHours(ctx, sqlc.SetIdentityQuietHoursParams{
			IdentityID: id, StartMin: int32(window.Start), EndMin: int32(window.End),
		})
	})
}
