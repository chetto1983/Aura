package mailfollow

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// Store is the follow-ups in Postgres (migrations 0190 to 0193). Every call runs as the identity, so RLS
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

// Close moves an open follow-up whose deadline is still judged to the state to, and reports false
// otherwise.
func (s *Store) Close(ctx context.Context, identityID string, id int64, to State, judged time.Time) (bool, error) {
	var moved int64
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, identity pgtype.UUID) error {
		var err error
		moved, err = q.CloseMailFollow(ctx, sqlc.CloseMailFollowParams{
			IdentityID: identity, ID: id, ToState: string(to), Deadline: optionalTime(judged),
		})
		return err
	})
	return moved == 1 && err == nil, err
}

// Postpone gives an open follow-up whose deadline is still judged the deadline next, and reports
// false otherwise.
func (s *Store) Postpone(ctx context.Context, identityID string, id int64, judged, next time.Time) (bool, error) {
	var moved int64
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, identity pgtype.UUID) error {
		var err error
		moved, err = q.PostponeMailFollow(ctx, sqlc.PostponeMailFollowParams{
			IdentityID: identity, ID: id, Deadline: optionalTime(judged), NextDeadline: optionalTime(next),
		})
		return err
	})
	return moved == 1 && err == nil, err
}

var errNotMoved = errors.New("the follow-up changed meanwhile")

// MoveThread moves an open follow-up from one thread to another, and reports false when it is not in
// from. A closed row of the new thread gives way to it; a watched one is ErrThreadFollowed.
func (s *Store) MoveThread(ctx context.Context, identityID string, id int64, from, to string) (bool, error) {
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, identity pgtype.UUID) error {
		if err := q.ReleaseMailFollowThread(ctx, sqlc.ReleaseMailFollowThreadParams{
			IdentityID: identity, ID: id, ToThread: to,
		}); err != nil {
			return err
		}
		moved, err := q.MoveMailFollowThread(ctx, sqlc.MoveMailFollowThreadParams{
			IdentityID: identity, ID: id, FromThread: from, ToThread: to,
		})
		if err == nil && moved == 0 {
			// The closed row comes back with the rollback.
			return errNotMoved
		}
		return err
	})
	switch {
	case errors.Is(err, errNotMoved):
		return false, nil
	case db.IsUniqueViolation(err):
		return false, ErrThreadFollowed
	}
	return err == nil, err
}

// Prune deletes the follow-ups closed before closedBefore.
func (s *Store) Prune(ctx context.Context, identityID string, closedBefore time.Time) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		return q.PruneMailFollows(ctx, sqlc.PruneMailFollowsParams{IdentityID: id, ClosedBefore: optionalTime(closedBefore)})
	})
}

// MarkFailing notes that account could not be read at now.
func (s *Store) MarkFailing(ctx context.Context, identityID, account string, now time.Time) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		return q.MarkMailFollowsFailing(ctx, sqlc.MarkMailFollowsFailingParams{
			IdentityID: id, Account: account, Now: optionalTime(now),
		})
	})
}

// ClearFailing ends account's outage.
func (s *Store) ClearFailing(ctx context.Context, identityID, account string) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		return q.ClearMailFollowsFailing(ctx, sqlc.ClearMailFollowsFailingParams{IdentityID: id, Account: account})
	})
}

// ClaimOutageNotice reports whether the caller is the one to tell account's outage, which it is
// when nothing was told since dueBefore.
func (s *Store) ClaimOutageNotice(ctx context.Context, identityID, account string, now, dueBefore time.Time) (bool, error) {
	var claimed int64
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		var err error
		claimed, err = q.ClaimMailFollowOutageNotice(ctx, sqlc.ClaimMailFollowOutageNoticeParams{
			IdentityID: id, Account: account, Now: optionalTime(now), DueBefore: optionalTime(dueBefore),
		})
		return err
	})
	return claimed > 0 && err == nil, err
}

// FailLists notes that no account could be listed at now, and reports whether the caller is the one to
// tell it: an account has failed since failingBefore, and was not told of since dueBefore.
func (s *Store) FailLists(ctx context.Context, identityID string, now, failingBefore, dueBefore time.Time) (bool, error) {
	var claimed int64
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		// Two sweeps, each waiting for the other's rows, would each see the notice still due.
		if err := q.LockMailFollows(ctx, identityID); err != nil {
			return err
		}
		if err := q.MarkMailFollowListsFailing(ctx, sqlc.MarkMailFollowListsFailingParams{
			IdentityID: id, Now: optionalTime(now),
		}); err != nil {
			return err
		}
		var err error
		claimed, err = q.ClaimMailFollowListsNotice(ctx, sqlc.ClaimMailFollowListsNoticeParams{
			IdentityID: id, Now: optionalTime(now), FailingBefore: optionalTime(failingBefore), DueBefore: optionalTime(dueBefore),
		})
		return err
	})
	return claimed > 0 && err == nil, err
}

// MoveLine sets the line of a watched follow-up when it is older than behind.
func (s *Store) MoveLine(ctx context.Context, identityID string, id int64, behind, line time.Time) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, identity pgtype.UUID) error {
		return q.MoveMailFollowLine(ctx, sqlc.MoveMailFollowLineParams{
			IdentityID: identity, ID: id, Behind: optionalTime(behind), LineAt: optionalTime(line),
		})
	})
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
		FailingSince: r.FailingSince.Time, FailureNotice: r.LastFailureNotice.Time, ListsFailed: r.ListsFailed,
	}
	if r.OriginConversationID.Valid {
		f.Origin = uuid.UUID(r.OriginConversationID.Bytes).String()
	}
	return f
}
