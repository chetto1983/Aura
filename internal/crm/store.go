// Package crm is the team CRM: the people of one workspace and the records they share, on the tables
// an installation already holds (docs/superpowers/specs/2026-12-27-crm-go-design.md).
package crm

import (
	"cmp"
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// Options is what a Store takes from outside the database.
type Options struct {
	// Now is the clock; nil is the computer's.
	Now func() time.Time
	// BaseURL is what the link to a record starts with.
	BaseURL string
	// Timezone is where the day begins and ends for a person who has set no time zone of their own,
	// an IANA name; empty is UTC.
	Timezone string
	// Files are the files of the records' texts; nil is an installation that keeps none.
	Files *Files
}

// Store answers for the CRM's database. It is safe for concurrent use.
type Store struct {
	db      database
	queries *sqlc.Queries
	options Options
	// odd holds the ids of the fields and options that could not be read in full, each logged once.
	odd *sync.Map
	// held is the email each person was last warned about, which another account holds.
	held *sync.Map
}

// database is the pool, or the one transaction a write is made in.
type database interface {
	sqlc.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
	CopyFrom(ctx context.Context, table pgx.Identifier, columns []string, rows pgx.CopyFromSource) (int64, error)
}

// New returns a Store on a database whose columns crmdb.CheckColumns has accepted.
func New(pool *pgxpool.Pool, opts Options) *Store {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	opts.Timezone = cmp.Or(opts.Timezone, "UTC")
	return &Store{db: pool, queries: sqlc.New(pool), options: opts, odd: &sync.Map{}, held: &sync.Map{}}
}

// in is the Store that reads and writes inside tx.
func (s *Store) in(tx pgx.Tx) *Store {
	inside := *s
	inside.db, inside.queries = tx, s.queries.WithTx(tx)
	return &inside
}

// now is the moment to write in a row: UTC, and cut to the second because Postgres would round it
// up, into the future.
func (s *Store) now() pgtype.Timestamp {
	return pgtype.Timestamp{Time: s.options.Now().UTC().Truncate(time.Second), Valid: true}
}
