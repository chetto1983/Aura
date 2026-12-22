package mailfollow

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// Store is the follow-ups in Postgres (migration 0190). Every call runs as the identity, so RLS
// keeps one person's mail out of another's reach.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore keeps the follow-ups in pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Upsert follows f's conversation, open: a row for it takes f's anchor and deadline, its line_at
// never moving back. It refuses with ErrTooMany when MaxOpen other conversations are open.
func (s *Store) Upsert(ctx context.Context, identityID string, f Follow) (Follow, error) {
	var origin pgtype.UUID
	if f.Origin != "" {
		var err error
		if origin, err = db.ParseUUID("origin conversation", f.Origin); err != nil {
			return Follow{}, err
		}
	}
	var out Follow
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		if err := q.LockMailFollows(ctx, identityID); err != nil {
			return err
		}
		others, err := q.CountOtherOpenMailFollows(ctx, sqlc.CountOtherOpenMailFollowsParams{
			IdentityID: id, Account: f.Account, ThreadID: f.ThreadID,
		})
		if err != nil {
			return err
		}
		if others >= MaxOpen {
			return ErrTooMany
		}
		row, err := q.UpsertMailFollow(ctx, sqlc.UpsertMailFollowParams{
			IdentityID: id, Account: f.Account, ThreadID: f.ThreadID, AnchorID: f.AnchorID,
			Counterpart: f.Counterpart, Subject: f.Subject, AnchorAt: optionalTime(f.AnchorAt),
			LineAt: optionalTime(f.LineAt), Deadline: optionalTime(f.Deadline), OriginConversationID: origin,
		})
		out = fromRow(row)
		return err
	})
	if err != nil {
		return Follow{}, err
	}
	return out, nil
}

// List is the open follow-ups by deadline, then those closed after closedSince, the latest first.
func (s *Store) List(ctx context.Context, identityID string, closedSince time.Time) ([]Follow, error) {
	var out []Follow
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		rows, err := q.ListMailFollows(ctx, sqlc.ListMailFollowsParams{
			IdentityID: id, ClosedSince: pgtype.Timestamptz{Time: closedSince, Valid: true},
		})
		for _, r := range rows {
			out = append(out, fromRow(r))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Transition moves a follow-up from one state to another, and reports false when it is not in from.
// A zero deadline or lineAt leaves the column as it is, and line_at never moves back.
func (s *Store) Transition(ctx context.Context, identityID string, id int64, from, to State, deadline, lineAt time.Time) (bool, error) {
	var moved int64
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, identity pgtype.UUID) error {
		var err error
		moved, err = q.TransitionMailFollow(ctx, sqlc.TransitionMailFollowParams{
			IdentityID: identity, ID: id, FromState: string(from), ToState: string(to),
			Deadline: optionalTime(deadline), LineAt: optionalTime(lineAt),
		})
		return err
	})
	return moved == 1 && err == nil, err
}

func (s *Store) tx(ctx context.Context, identityID string, fn func(*sqlc.Queries, pgtype.UUID) error) error {
	id, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return err
	}
	return db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error { return fn(q, id) })
}

// optionalTime is NULL for the zero time.
func optionalTime(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()}
}

func fromRow(r sqlc.AuraMailFollows) Follow {
	f := Follow{
		ID: r.ID, Account: r.Account, ThreadID: r.ThreadID, AnchorID: r.AnchorID,
		Counterpart: r.Counterpart, Subject: r.Subject, AnchorAt: r.AnchorAt.Time, LineAt: r.LineAt.Time,
		Deadline: r.Deadline.Time, ChangedAt: r.ChangedAt.Time, State: State(r.State),
	}
	if r.OriginConversationID.Valid {
		f.Origin = uuid.UUID(r.OriginConversationID.Bytes).String()
	}
	return f
}
