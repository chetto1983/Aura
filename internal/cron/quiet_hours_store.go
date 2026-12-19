package cron

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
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

// SetQuietWindow keeps the person's window (nil turns their quiet hours off) and moves the notices
// it already holds, in one transaction: either both happen or neither does. Off, or a window that
// is not active now, makes each held notice due now; an active window holds it until its new end,
// on loc's wall clock, the person's own. A notice already released is not held again, and a row on
// a send's retry backoff is never a held one (LockHeldQuietNotices).
func (s *Store) SetQuietWindow(ctx context.Context, identityID string, window *QuietWindow, loc *time.Location) error {
	id, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return err
	}
	owner := uuid.UUID(id.Bytes).String()
	return db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		// Locked before the window is written, so a second save waits and then re-stamps with its own.
		held, err := q.LockHeldQuietNotices(ctx, owner)
		if err != nil {
			return err
		}
		if window == nil {
			err = q.DeleteIdentityQuietHours(ctx, id)
		} else {
			err = q.SetIdentityQuietHours(ctx, sqlc.SetIdentityQuietHoursParams{
				IdentityID: id, StartMin: int32(window.Start), EndMin: int32(window.End),
			})
		}
		if err != nil {
			return err
		}
		at := time.Now().UTC()
		if window != nil {
			if end, ok := window.endIn(loc, at); ok {
				at = end
			}
		}
		for _, notice := range held {
			if err := q.RestampHeldQuietNotice(ctx, sqlc.RestampHeldQuietNoticeParams{
				NotifyAfter: tsOrNull(at), ID: notice, IdentityID: owner,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}
