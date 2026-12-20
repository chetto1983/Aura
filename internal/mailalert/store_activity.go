package mailalert

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/db/sqlc"
)

// Alerted is one mail that reached the person, as the Activity panel shows it. From and Subject
// are empty when the ledger never read the mail's text.
type Alerted struct {
	Ref           int64
	From, Subject string
	NotUseful     bool
	At            time.Time
}

// AlertedBetween returns the person's alerted mail judged in [from, to), oldest first.
func (s *Store) AlertedBetween(ctx context.Context, identityID string, from, to time.Time) ([]Alerted, error) {
	var out []Alerted
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		rows, err := q.ListAlertedMail(ctx, sqlc.ListAlertedMailParams{IdentityID: id, FromTime: pgTime(from), ToTime: pgTime(to)})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, Alerted{
				Ref: r.Ref, From: r.FromAddress.String, Subject: r.Subject.String,
				NotUseful: r.Feedback.String == "not_useful", At: r.JudgedAt.Time,
			})
		}
		return nil
	})
	return out, err
}

// Outage is the stretch the alerts have been unable to work: since when, and the cause it began
// under, "" when the row does not say. The zero value is no outage.
type Outage struct {
	Since time.Time
	Cause string
}

// Outage reads the person's open stretch of failures; none is the zero Outage.
func (s *Store) Outage(ctx context.Context, identityID string) (Outage, error) {
	var out Outage
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		row, err := q.GetMailAlertSettings(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !row.FailingSince.Valid) {
			return nil
		}
		if err != nil {
			return err
		}
		out = Outage{Since: row.FailingSince.Time, Cause: row.FailingCause.String}
		return nil
	})
	return out, err
}
