// Package push tells a person's devices something with the cockpit closed, over Web Push
// (docs/superpowers/specs/2026-12-23-push-notifications-design.md): the install's key pair, the
// browsers that turned the notifications on, one message to one of them, and the sweep that tells
// them what waits for their person and what Aura finished.
//
// Nothing here names a device's endpoint, its keys or a notice's words in an error or a log line: a
// line names the push service's host and its answer.
package push

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/secret"
)

// keyDerivationInfo separates this store's wrapping key from every other one derived from
// AURA_AUTHULA_SECRET (internal/secret.NewSealer).
const keyDerivationInfo = "aura-push-v1"

// Store keeps the install's key pair and each person's devices, and sends to them. It knows who is
// using the cockpit, because their page says so.
type Store struct {
	Presence
	pool   *pgxpool.Pool
	sealer *secret.Sealer
	client *http.Client
}

// New builds the store. authulaSecretHex is AURA_AUTHULA_SECRET; a malformed one is refused.
func New(pool *pgxpool.Pool, authulaSecretHex string) (*Store, error) {
	if pool == nil {
		return nil, errors.New("push: nil pool")
	}
	sealer, err := secret.NewSealer(authulaSecretHex, keyDerivationInfo)
	if err != nil {
		return nil, fmt.Errorf("push: %w", err)
	}
	return &Store{pool: pool, sealer: sealer, client: newClient()}, nil
}

// keyPair is the install's VAPID pair (RFC 8292), both halves in URL-safe base64.
type keyPair struct{ public, private string }

// PublicKey is the key a browser subscribes with. The pair is made the first time one asks.
func (s *Store) PublicKey(ctx context.Context) (string, error) {
	pair, err := s.keys(ctx)
	return pair.public, err
}

// keys returns the stored pair, making it when there is none or when AURA_AUTHULA_SECRET changed
// and the private half no longer opens. Of several callers that make one, the first wins and all of
// them read it back.
func (s *Store) keys(ctx context.Context) (keyPair, error) {
	q := sqlc.New(s.pool)
	stored, err := q.GetPushKeys(ctx)
	absent := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !absent {
		return keyPair{}, fmt.Errorf("push: read the key pair: %w", err)
	}
	if !absent {
		private, err := s.sealer.Open(stored.PrivateKeyEnc)
		if err == nil {
			return keyPair{public: stored.PublicKey, private: string(private)}, nil
		}
		slog.Warn("push: the stored key pair does not open, making another", "err", err)
	}

	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return keyPair{}, fmt.Errorf("push: make the key pair: %w", err)
	}
	sealed, err := s.sealer.Seal([]byte(private))
	if err != nil {
		return keyPair{}, fmt.Errorf("push: seal the key pair: %w", err)
	}
	if absent {
		err = q.InsertPushKeysIfAbsent(ctx, sqlc.InsertPushKeysIfAbsentParams{PublicKey: public, PrivateKeyEnc: sealed})
	} else {
		err = q.ReplacePushKeys(ctx, sqlc.ReplacePushKeysParams{
			PublicKey: public, PrivateKeyEnc: sealed, ReplacedPublicKey: stored.PublicKey,
		})
	}
	if err != nil {
		return keyPair{}, fmt.Errorf("push: keep the key pair: %w", err)
	}

	stored, err = q.GetPushKeys(ctx)
	if err != nil {
		return keyPair{}, fmt.Errorf("push: read the key pair back: %w", err)
	}
	opened, err := s.sealer.Open(stored.PrivateKeyEnc)
	if err != nil {
		return keyPair{}, fmt.Errorf("push: open the key pair: %w", err)
	}
	return keyPair{public: stored.PublicKey, private: string(opened)}, nil
}
