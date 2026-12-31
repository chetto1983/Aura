package steer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrWorkerScope rejects coordinates that cannot name an owned worker incarnation.
var ErrWorkerScope = errors.New("steer: invalid worker scope")

type workerScope struct {
	owner  pgtype.UUID
	worker pgtype.Text
	run    pgtype.Text
}

func newWorkerScope(ctx context.Context, conv, childID, runID string) (workerScope, error) {
	if ctx == nil || childID == "" || len(childID) > 128 {
		return workerScope{}, ErrWorkerScope
	}
	owner, err := uuid.Parse(identityctx.IdentityID(ctx))
	if err != nil {
		return workerScope{}, ErrWorkerScope
	}
	if _, err := uuid.Parse(conv); err != nil {
		return workerScope{}, ErrWorkerScope
	}
	run, ok := strings.CutPrefix(runID, "run-")
	if !ok {
		return workerScope{}, ErrWorkerScope
	}
	if _, err := uuid.Parse(run); err != nil {
		return workerScope{}, ErrWorkerScope
	}
	return workerScope{
		owner:  pgtype.UUID{Bytes: owner, Valid: true},
		worker: pgtype.Text{String: childID, Valid: true},
		run:    pgtype.Text{String: runID, Valid: true},
	}, nil
}

// MaxCorrections is how many changes one background job keeps.
const MaxCorrections = 8

// ErrTooManyCorrections refuses a change to a job that already keeps MaxCorrections.
var ErrTooManyCorrections = errors.New("steer: the job takes no more corrections")

// CorrectionID names the change that ctx's operation makes: the operation repeated after a crash is
// the same change.
func CorrectionID(ctx context.Context, owner string) (string, error) {
	op, ok := idempotency.OperationFromContext(ctx)
	if !ok || op.Key.IdentityID != owner {
		return "", idempotency.ErrOperationContext
	}
	return string(op.Key.Scope) + ":" + op.Key.Key, nil
}

// CheckText refuses what Push would refuse of a text by itself.
func (s *PostgresStore) CheckText(text string) error {
	limit := defaultMaxBytes
	if s != nil {
		limit = s.cfg.MaxBytes
	}
	if strings.TrimSpace(text) == "" {
		return ErrEmpty
	}
	// Byte semantics, not runes: the cap bounds storage and wire size.
	if len(text) > limit {
		return ErrTooLarge
	}
	return nil
}

// Read are the ids (CorrectionID) of the changes the worker drained. A request to its model follows
// every drain, so it has read them, except when that request fails: the run then fails too, or, out of
// steps, closes with a digest of its own that no model wrote.
func (i *WorkerInbox) Read() []string {
	if i == nil {
		return nil
	}
	return i.read
}

// PushWorker binds the queued correction to the host-resolved execution. The operation key covers a
// call repeated after a crash; one call corrects every worker of a job, so the run is part of it.
func (s *PostgresStore) PushWorker(ctx context.Context, conv, childID, runID, text string) error {
	scope, err := newWorkerScope(ctx, conv, childID, runID)
	if err != nil {
		return err
	}
	id, err := CorrectionID(ctx, scope.owner.String())
	if err != nil {
		return err
	}
	return s.push(ctx, conv, "cockpit", text, workerSteerPrefix+id+":"+runID, scope)
}

// workerSteerPrefix opens the delivery key of a correction: its CorrectionID and the run follow.
const workerSteerPrefix = "worker-steer:"

// WorkerInbox implements the existing agent drain contract without treating the
// flat worker session as a conversation UUID or exposing its rows to the parent.
type WorkerInbox struct {
	store          *PostgresStore
	ctx            context.Context
	conversationID string
	scope          workerScope
	read           []string
}

// ForWorker binds the existing drain interface to one host-resolved execution.
func (s *PostgresStore) ForWorker(ctx context.Context, conv, childID, runID string) (*WorkerInbox, error) {
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("steer: worker store is not configured")
	}
	scope, err := newWorkerScope(ctx, conv, childID, runID)
	if err != nil {
		return nil, err
	}
	return &WorkerInbox{store: s, ctx: ctx, conversationID: conv, scope: scope}, nil
}

// Drain consumes only this incarnation's corrections, never a parent or sibling inbox.
func (i *WorkerInbox) Drain(sessionID string) []Message {
	if i == nil || sessionID != i.conversationID+"-swarm-"+i.scope.worker.String {
		return nil
	}
	msgs := i.store.drain(i.ctx, i.conversationID, i.scope)
	for _, msg := range msgs {
		i.read = append(i.read, strings.TrimSuffix(strings.TrimPrefix(msg.deliveryKey, workerSteerPrefix), ":"+i.scope.run.String))
	}
	return msgs
}

// Close rejects unapplied corrections after the registry has closed control admission.
func (i *WorkerInbox) Close() error {
	if i == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(i.ctx), 5*time.Second)
	defer cancel()
	return db.WithTx(ctx, i.store.pool, func(q *sqlc.Queries) error {
		if err := q.LockSteerConversation(ctx, i.conversationID); err != nil {
			return err
		}
		_, err := q.ExpireWorkerRunSteers(ctx, sqlc.ExpireWorkerRunSteersParams{
			IdentityID: i.scope.owner, ConversationID: i.conversationID, TargetRunID: i.scope.run,
		})
		return err
	})
}
