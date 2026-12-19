package mailalert

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/db/sqlc"
)

// Fail notes the failing tick and claims the alarm in one transaction. The claim is an UPDATE that
// re-checks its WHERE on the row's latest version, so two ticks racing tell the alarm once between
// them, and one that crashed after the claim lost it rather than telling it twice.
func (s *Store) Fail(ctx context.Context, identityID string, now time.Time, after time.Duration) (bool, error) {
	alarm := false
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		if err := q.MarkMailAlertFailing(ctx, sqlc.MarkMailAlertFailingParams{IdentityID: id, Now: pgTime(now)}); err != nil {
			return err
		}
		_, err := q.ClaimMailAlertFailingAlarm(ctx, sqlc.ClaimMailAlertFailingAlarmParams{IdentityID: id, Due: pgTime(now.Add(-after))})
		alarm = err == nil
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	return alarm && err == nil, err
}

// ClearFailing ends the run of failures, so a later one counts its hour from its own start.
func (s *Store) ClearFailing(ctx context.Context, identityID string) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		return q.ClearMailAlertFailing(ctx, id)
	})
}

// NameAccounts keeps failing as the accounts named as needing re-authorization, and returns those
// that were not named before. An account that left the list is forgotten, so it can be named again.
func (s *Store) NameAccounts(ctx context.Context, identityID string, failing []string) ([]string, error) {
	var added []string
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		named, err := q.LockMailAlertAlarmedAccounts(ctx, id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		added = added[:0]
		for _, a := range failing {
			if !slices.Contains(named, a) {
				added = append(added, a)
			}
		}
		if len(added) == 0 && len(named) == len(failing) {
			return nil
		}
		return q.SetMailAlertAlarmedAccounts(ctx, sqlc.SetMailAlertAlarmedAccountsParams{IdentityID: id, Accounts: failing})
	})
	if err != nil {
		return nil, err
	}
	return added, nil
}

// DeferTags makes the day's tag pass due again at retryAt: a pass that failed is not stamped as
// read, but it is not run again at the next tick either.
func (s *Store) DeferTags(ctx context.Context, identityID string, retryAt time.Time) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		return q.StampMailAlertTagsAt(ctx, sqlc.StampMailAlertTagsAtParams{IdentityID: id, At: pgTime(retryAt.Add(-tagPassEvery))})
	})
}
