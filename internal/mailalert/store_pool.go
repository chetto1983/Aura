package mailalert

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/db/sqlc"
)

// Pool is the identity's read mail received since since that carries a mark (poolEntry).
func (s *Store) Pool(ctx context.Context, identityID string, since time.Time) ([]Marked, error) {
	var out []Marked
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		rows, err := q.MailAlertPool(ctx, sqlc.MailAlertPoolParams{IdentityID: id, Since: pgTime(since)})
		if err != nil {
			return err
		}
		for _, r := range rows {
			row := Row{
				Account: r.Account, MessageID: r.MessageID, Received: r.ReceivedAt.Time, Verdict: Verdict(r.Verdict),
				Text: Text{From: r.FromAddress.String, Subject: r.Subject.String, Lead: r.Lead.String},
			}
			if it, ok := poolEntry(row, r.Tagged, r.Feedback.String); ok {
				out = append(out, it)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// TakeModelCall counts one decision call of the day that began at day, before it is made, and is
// false once the day holds dailyModelCalls: one atomic upsert, so ticks racing on the identity
// never take more between them.
func (s *Store) TakeModelCall(ctx context.Context, identityID string, day time.Time) (bool, error) {
	taken := true
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		_, err := q.TakeMailAlertModelCall(ctx, sqlc.TakeMailAlertModelCallParams{IdentityID: id, Day: pgTime(day), Cap: dailyModelCalls})
		if errors.Is(err, pgx.ErrNoRows) {
			taken = false
			return nil
		}
		return err
	})
	return taken && err == nil, err
}

// MarkTagged sets the tags whole in one transaction, the rows of keys tagged and every other one
// not, and stamps the pass. A key with no row is left alone: the pass wrote the rows it could.
func (s *Store) MarkTagged(ctx context.Context, identityID string, keys []Key) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		if err := q.UntagMailAlertRows(ctx, id); err != nil {
			return err
		}
		for _, k := range keys {
			if err := q.TagMailAlertRow(ctx, sqlc.TagMailAlertRowParams{IdentityID: id, Account: k.Account, MessageID: k.MessageID}); err != nil {
				return err
			}
		}
		return q.StampMailAlertTags(ctx, id)
	})
}

// DropUnjudged settles as dropped every unjudged mail received before before, and counts them.
func (s *Store) DropUnjudged(ctx context.Context, identityID string, before time.Time) (int, error) {
	var n int64
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		var err error
		n, err = q.DropMailAlertUnjudged(ctx, sqlc.DropMailAlertUnjudgedParams{IdentityID: id, Before: pgTime(before)})
		return err
	})
	return int(n), err
}
