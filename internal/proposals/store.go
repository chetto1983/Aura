package proposals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// goneKept is how many titles started or set aside the next looks still see.
const goneKept = 20

// Store is the proposals in Postgres (migration 0199). Every call runs as the identity, so RLS keeps
// one person's out of another's reach.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore keeps the proposals in pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Read is the page as the person opens it at now, which it notes: the proposals that still make
// sense.
func (s *Store) Read(ctx context.Context, identityID string, now time.Time) (Page, error) {
	var page Page
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		row, err := q.SeeProposals(ctx, sqlc.SeeProposalsParams{IdentityID: id, SeenAt: timestamp(now)})
		if err != nil {
			return err
		}
		page, err = pageFromRow(row)
		return err
	})
	if err != nil {
		return Page{}, fmt.Errorf("read the proposals: %w", err)
	}
	page.Items = slices.DeleteFunc(page.Items, func(i Item) bool { return !i.current(now) })
	return page, nil
}

// Last is the page as it stands, without opening it. A person who never opened it has the zero one.
func (s *Store) Last(ctx context.Context, identityID string) (Page, error) {
	var page Page
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		row, err := q.GetProposals(ctx, id)
		if err != nil {
			return err
		}
		page, err = pageFromRow(row)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Page{}, nil
	}
	if err != nil {
		return Page{}, fmt.Errorf("read the last proposals: %w", err)
	}
	return page, nil
}

// Replace puts a look's proposals in place of the ones that are left, except a title the person
// started or set aside, even while the look was at work.
func (s *Store) Replace(ctx context.Context, identityID string, items []Item, now time.Time) error {
	err := s.change(ctx, identityID, func(page *Page) bool {
		page.Items = slices.DeleteFunc(slices.Clone(items), func(i Item) bool {
			return slices.ContainsFunc(page.Gone, func(title string) bool { return itemID(title) == i.ID })
		})
		page.LookedAt = now
		return true
	})
	if err != nil {
		return fmt.Errorf("replace the proposals: %w", err)
	}
	return nil
}

// Looked notes a look that ended at now and left nothing usable.
func (s *Store) Looked(ctx context.Context, identityID string, now time.Time) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		return q.MarkProposalsLooked(ctx, sqlc.MarkProposalsLookedParams{IdentityID: id, LookedAt: timestamp(now)})
	})
}

// Leave takes away a proposal the person started or set aside, and reports false when it was already
// gone.
func (s *Store) Leave(ctx context.Context, identityID, id string) (bool, error) {
	left := false
	err := s.change(ctx, identityID, func(page *Page) bool {
		at := slices.IndexFunc(page.Items, func(i Item) bool { return i.ID == id })
		if at < 0 {
			return false
		}
		page.Gone = append(page.Gone, page.Items[at].Title)
		page.Gone = page.Gone[max(0, len(page.Gone)-goneKept):]
		page.Items = slices.Delete(page.Items, at, at+1)
		left = true
		return true
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("leave a proposal: %w", err)
	}
	return left, nil
}

// change edits the person's row under its lock, and saves it when edit says so.
func (s *Store) change(ctx context.Context, identityID string, edit func(*Page) bool) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		row, err := q.LockProposals(ctx, id)
		if err != nil {
			return err
		}
		page, err := pageFromRow(row)
		if err != nil || !edit(&page) {
			return err
		}
		// Appended to an empty list, so a nil one is saved as [] and not as null.
		items, err := json.Marshal(append([]Item{}, page.Items...))
		if err != nil {
			return err
		}
		gone, err := json.Marshal(append([]string{}, page.Gone...))
		if err != nil {
			return err
		}
		return q.SaveProposals(ctx, sqlc.SaveProposalsParams{
			IdentityID: id, Items: items, Gone: gone, LookedAt: timestamp(page.LookedAt),
		})
	})
}

// Chat is one of the person's own chats: its title, their last words and the last answer.
type Chat struct {
	Title, Asked, Answered string
}

// Chats is the cockpit chats the person wrote in after since, the latest first.
func (s *Store) Chats(ctx context.Context, identityID string, since time.Time) ([]Chat, error) {
	var out []Chat
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		rows, err := q.ListRecentChats(ctx, sqlc.ListRecentChatsParams{IdentityID: id, Since: timestamp(since)})
		for _, r := range rows {
			out = append(out, Chat(r))
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list the recent chats: %w", err)
	}
	return out, nil
}

func (s *Store) tx(ctx context.Context, identityID string, fn func(*sqlc.Queries, pgtype.UUID) error) error {
	id, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return err
	}
	return db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error { return fn(q, id) })
}

// timestamp is NULL for the zero time.
func timestamp(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()}
}

func pageFromRow(r sqlc.AuraProposals) (Page, error) {
	page := Page{LookedAt: r.LookedAt.Time, SeenAt: r.SeenAt.Time}
	if err := json.Unmarshal(r.Items, &page.Items); err != nil {
		return Page{}, fmt.Errorf("decode the items: %w", err)
	}
	if err := json.Unmarshal(r.Gone, &page.Gone); err != nil {
		return Page{}, fmt.Errorf("decode the titles gone: %w", err)
	}
	return page, nil
}
