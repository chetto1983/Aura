package mailalert

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// Store is the Ledger and the settings in Postgres (migrations 0175 to 0178). Every call runs as the
// identity, so RLS keeps one person's mail out of another's reach.
type Store struct {
	pool *pgxpool.Pool
}

var (
	_ Ledger        = (*Store)(nil)
	_ SettingsStore = (*Store)(nil)
)

// NewStore keeps the ledger in pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Seen is which of keys hold a settled verdict; an unjudged row is asked again.
func (s *Store) Seen(ctx context.Context, identityID string, keys []Key) (map[Key]bool, error) {
	seen := map[Key]bool{}
	if len(keys) == 0 {
		return seen, nil
	}
	ids := make([]string, 0, len(keys))
	asked := make(map[Key]bool, len(keys))
	for _, k := range keys {
		ids = append(ids, k.MessageID)
		asked[k] = true
	}
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		rows, err := q.SeenMailAlertRows(ctx, sqlc.SeenMailAlertRowsParams{IdentityID: id, MessageIds: ids})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if k := (Key{Account: r.Account, MessageID: r.MessageID}); asked[k] {
				seen[k] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return seen, nil
}

// Record writes the rows in one transaction, a tick's verdicts landing together or not at all, and
// returns the ref of each row it wrote. A row already settled is left as it is and has none: the
// upsert returns no row for it, which ends no transaction.
func (s *Store) Record(ctx context.Context, identityID string, rows []Row) (map[Key]int64, error) {
	refs := map[Key]int64{}
	if len(rows) == 0 {
		return refs, nil
	}
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		for _, r := range rows {
			ref, err := q.RecordMailAlertRow(ctx, recordParams(id, r))
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			refs[r.Key] = ref
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return refs, nil
}

// Prune forgets the mail received before before.
func (s *Store) Prune(ctx context.Context, identityID string, before time.Time) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		return q.PruneMailAlertLedger(ctx, sqlc.PruneMailAlertLedgerParams{IdentityID: id, Before: pgTime(before)})
	})
}

// Known is the accounts the alerts have settled once; a person who never switched on knows none.
func (s *Store) Known(ctx context.Context, identityID string) (map[string]bool, error) {
	known := map[string]bool{}
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		accounts, err := q.GetMailAlertKnownAccounts(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, a := range accounts {
			known[a] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return known, nil
}

// Learn adds accounts to the known ones.
func (s *Store) Learn(ctx context.Context, identityID string, accounts []string) error {
	if len(accounts) == 0 {
		return nil
	}
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		return q.LearnMailAlertAccounts(ctx, sqlc.LearnMailAlertAccountsParams{IdentityID: id, Accounts: accounts})
	})
}

// Get reads the person's choices; a person who never chose has the defaults.
func (s *Store) Get(ctx context.Context, identityID string) (Settings, error) {
	got := defaultSettings
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		row, err := q.GetMailAlertSettings(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		got = Settings{
			Sentence: row.Sentence, Memory: row.Memory, Documents: row.Documents, Threshold: row.Threshold,
			TagsReadAt: row.TagsReadAt.Time,
		}
		return nil
	})
	return got, err
}

// Change is what the person set; a nil field is left as it was.
type Change struct {
	Sentence          *string
	Memory, Documents *bool
}

// Apply keeps every field given in one transaction, so a write that fails keeps none. The sentence
// is kept as CleanSentence leaves it; one past SentenceRunes is refused before the database is asked.
func (s *Store) Apply(ctx context.Context, identityID string, c Change) error {
	var sentence string
	if c.Sentence != nil {
		clean, err := CleanSentence(*c.Sentence)
		if err != nil {
			return err
		}
		sentence = clean
	}
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		if c.Sentence != nil {
			if err := q.SetMailAlertSentence(ctx, sqlc.SetMailAlertSentenceParams{IdentityID: id, Sentence: sentence}); err != nil {
				return err
			}
		}
		if c.Memory != nil {
			if err := q.SetMailAlertMemory(ctx, sqlc.SetMailAlertMemoryParams{IdentityID: id, Memory: *c.Memory}); err != nil {
				return err
			}
		}
		if c.Documents != nil {
			return q.SetMailAlertDocuments(ctx, sqlc.SetMailAlertDocumentsParams{IdentityID: id, Documents: *c.Documents})
		}
		return nil
	})
}

func (s *Store) tx(ctx context.Context, identityID string, fn func(*sqlc.Queries, pgtype.UUID) error) error {
	id, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return err
	}
	return db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error { return fn(q, id) })
}

// recordParams keeps an empty sender, subject or lead NULL: a seen or skipped mail was never read.
func recordParams(id pgtype.UUID, r Row) sqlc.RecordMailAlertRowParams {
	return sqlc.RecordMailAlertRowParams{
		IdentityID: id, Account: r.Account, MessageID: r.MessageID, ReceivedAt: pgTime(r.Received),
		Verdict: string(r.Verdict), Probability: pgFloat(r.Probability), Threshold: pgFloat(r.Threshold),
		Reason: r.Reason, FromAddress: pgText(r.Text.From), Subject: pgText(r.Text.Subject), Lead: pgText(r.Text.Lead),
	}
}

func pgTime(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func pgFloat(f *float64) pgtype.Float8 {
	if f == nil {
		return pgtype.Float8{}
	}
	return pgtype.Float8{Float64: *f, Valid: true}
}

func pgText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
