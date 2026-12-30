package steer

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore is the Postgres-backed queue (D-06) of steers and of ended jobs' results
// (jobs.go): the sole implementation of the shipped Push/Drain contract. It satisfies
// agent.SteerInbox's Drain(conv string) []Message unchanged, and the Push(conv, source,
// text string) error signature the AG-UI steer route and the Telegram dispatch call
// verbatim.
type PostgresStore struct {
	pool *pgxpool.Pool
	cfg  Config
	now  func() time.Time
}

// NewPostgresStore builds a Postgres-backed store from the
// resolved caps and TTL. A non-positive Max/MaxBytes falls back to the package
// default, mirroring the deleted in-memory Inbox's own New (a cap exists to bound
// storage, not to be silently disabled by an unset/zero env value); a non-positive TTL
// is left as-is (Push's own <=0-disables-expiry contract, the AURA_ASKUSER_PAUSE_TTL_SEC
// precedent — NOT a default substitution).
func NewPostgresStore(pool *pgxpool.Pool, cfg Config) *PostgresStore {
	if cfg.Max <= 0 {
		cfg.Max = defaultMax
	}
	if cfg.MaxBytes <= 0 {
		cfg.MaxBytes = defaultMaxBytes
	}
	return &PostgresStore{pool: pool, cfg: cfg, now: time.Now}
}

// Push enqueues text for conv, tagged with source (the channel that produced it — the
// cockpit HTTP route, the Telegram dispatch path, or one of Aura's own). Validates in order —
// empty/whitespace, oversize, per-conversation capacity — returning a distinct sentinel for
// each so a caller never has to string-match. A refused Push never touches the queue.
//
// Push's signature carries neither a context.Context nor an identity: it is called
// verbatim as (conv, source, text string) error by internal/agui/server_run_steer.go and
// internal/channels/telegram/bot_dispatch_steer.go, neither of which may change. The
// owning identity is derived server-side from conv via aura.conversation_owner()
// (migration 0103) inside the SAME guarded INSERT that enforces the capacity cap — see
// that migration's header for why a context.Background()-scoped plain transaction,
// rather than db.WithIdentityTx, is correct here.
func (s *PostgresStore) Push(conv, source, text string) error {
	return s.push(context.Background(), conv, source, text, "", workerScope{})
}

// push is Push and PushWorker's shared body. A repeated deliveryKey keeps the first row.
func (s *PostgresStore) push(ctx context.Context, conv, source, text, deliveryKey string, scope workerScope) error {
	// The nil-receiver guard MUST run before any field access on s: a
	// *PostgresStore boxed into an interface (telegram.Deps.Steer,
	// agui's steerPusher) can be a non-nil interface wrapping a nil pointer
	// (the classic Go nil-interface trap), and `s.cfg` below would
	// nil-pointer-panic on that value before ever reaching s.pool.
	if s == nil {
		return fmt.Errorf("steer: push: store is not configured")
	}
	if strings.TrimSpace(text) == "" {
		return ErrEmpty
	}
	// Byte semantics, not runes: the cap bounds storage and wire size, and a rune cap
	// would let a multi-byte body exceed the byte bound it exists to enforce.
	// len(string) in Go already IS the encoded byte length.
	if size := len([]byte(text)); size > s.cfg.MaxBytes {
		return ErrTooLarge
	}
	if s.pool == nil {
		return fmt.Errorf("steer: push: store is not configured")
	}

	var affected int64
	err := db.WithTx(ctx, s.pool, func(q *sqlc.Queries) error {
		if err := q.LockSteerConversation(ctx, conv); err != nil {
			return err
		}
		var qErr error
		affected, qErr = q.PushSteerRow(ctx, sqlc.PushSteerRowParams{
			ConversationID:     conv,
			Source:             source,
			Body:               text,
			ExpiresAt:          expiryAfter(s.now(), s.cfg.SteerTTL),
			MaxQueue:           int32(s.cfg.Max), //nolint:gosec // Config.Max is an operator-configured cap, always small.
			DeliveryKey:        pgtype.Text{String: deliveryKey, Valid: deliveryKey != ""},
			TargetWorkerID:     scope.worker,
			TargetRunID:        scope.run,
			ExpectedIdentityID: scope.owner,
		})
		return qErr
	})
	if err != nil {
		return fmt.Errorf("steer: push %s: %w", conv, err)
	}
	if affected > 0 {
		return nil
	}
	return s.diagnosePushRefusal(ctx, conv)
}

// diagnosePushRefusal runs the cheap owner-only probe PushSteerRow's guarded insert
// leaves for the (overwhelmingly rare) 0-row case: NULL means conv has no resolvable
// owner (a wiring-shaped error — the caller supplied a conversation id nothing owns),
// non-NULL means the (identity, conv) queue was already at Config.Max (ErrQueueFull,
// preserving the deleted in-memory Inbox's exact per-conversation cap semantic).
//
// Rejects a non-uuid conv up front rather than letting Postgres do it: conv flows into
// aura.conversation_owner(text) (migration 0103, cast INSIDE the function body), so a
// malformed conv would otherwise surface as an opaque server-side cast error instead of
// this named one.
func (s *PostgresStore) diagnosePushRefusal(ctx context.Context, conv string) error {
	if _, parseErr := uuid.Parse(conv); parseErr != nil {
		return fmt.Errorf("steer: push: conversation id %q is not a valid uuid: %w", conv, parseErr)
	}
	var owner pgtype.UUID
	err := db.WithTx(ctx, s.pool, func(q *sqlc.Queries) error {
		var qErr error
		owner, qErr = q.ConversationOwner(ctx, conv)
		return qErr
	})
	if err != nil {
		return fmt.Errorf("steer: push: resolve owner of %s: %w", conv, err)
	}
	if !owner.Valid {
		return fmt.Errorf("steer: push: conversation %s has no resolvable owner", conv)
	}
	return ErrQueueFull
}

// Drain returns every undrained, unexpired steer queued for conv, in FIFO (created_at,
// id) order, marking them drained in the same statement — a second Drain on the same
// conv returns empty. A row past its own expires_at is excluded even before the sweep
// catches up (lazy expiry on read).
//
// Drain's signature carries no context.Context either (agent.SteerInbox's
// Drain(conv string) []Message, unchanged) and no error return, so a malformed conv or a
// transient DB failure degrades to an empty slice with a WARN log — the same
// best-effort posture conversations.ScanOrphans already uses for a background
// operation with no channel to report failure through. The agent's drainSteer/
// deliverLeftoverSteer already treat an empty drain as "nothing to deliver", never as
// fatal.
func (s *PostgresStore) Drain(conv string) []Message {
	return s.drain(context.Background(), conv, workerScope{})
}

func (s *PostgresStore) drain(ctx context.Context, conv string, scope workerScope) []Message {
	if s == nil || s.pool == nil {
		return nil
	}
	if _, parseErr := uuid.Parse(conv); parseErr != nil {
		slog.Warn("steer: drain: conversation id is not a valid uuid", "conv", redact.Line(conv), "err", parseErr)
		return nil
	}
	var rows []sqlc.DrainSteerRowsRow
	err := db.WithTx(ctx, s.pool, func(q *sqlc.Queries) error {
		var qErr error
		rows, qErr = q.DrainSteerRows(ctx, sqlc.DrainSteerRowsParams{
			ConversationID: conv, ExpectedIdentityID: scope.owner, TargetRunID: scope.run,
		})
		return qErr
	})
	if err != nil {
		slog.Warn("steer: drain failed", "conv", redact.Line(conv), "err", err)
		return nil
	}
	msgs := make([]Message, 0, len(rows))
	for _, r := range rows {
		msgs = append(msgs, Message{
			ID:      r.ID.String(),
			Source:  r.Source,
			Text:    r.Body,
			Arrived: r.CreatedAt.Time,
		})
	}
	return msgs
}

// Hold keeps conv's queued rows from expiring while a parked turn of conv is open (D24): the
// steer waits for the turn to close rather than lapsing, or being skipped by Drain, while the
// operator decides. A job's result has no expiry to hold.
func (s *PostgresStore) Hold(ctx context.Context, conv string) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("steer: hold: store is not configured")
	}
	if err := db.WithTx(ctx, s.pool, func(q *sqlc.Queries) error {
		_, err := q.HoldSteerRows(ctx, conv)
		return err
	}); err != nil {
		return fmt.Errorf("steer: hold %s: %w", conv, err)
	}
	return nil
}

// Release gives conv's held steers their TTL back, counted from now: a held steer's clock starts
// when the parked turn closes. With the TTL off they were never given an expiry.
func (s *PostgresStore) Release(ctx context.Context, conv string) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("steer: release: store is not configured")
	}
	expires := expiryAfter(s.now(), s.cfg.SteerTTL)
	if !expires.Valid {
		return nil
	}
	params := sqlc.ReleaseSteerRowsParams{ConversationID: conv, ExpiresAt: expires}
	if err := db.WithTx(ctx, s.pool, func(q *sqlc.Queries) error {
		_, err := q.ReleaseSteerRows(ctx, params)
		return err
	}); err != nil {
		return fmt.Errorf("steer: release %s: %w", conv, err)
	}
	return nil
}

// expiryAfter is the expires_at a steer with ttl gets at now; NULL when ttl is off.
func expiryAfter(now time.Time, ttl time.Duration) pgtype.Timestamptz {
	if ttl <= 0 {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: now.Add(ttl), Valid: true}
}
