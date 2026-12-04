package askuser

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// store_identity.go holds the Phase-36 owner-scoped approval surface (MUSR-01 / D-06).
// Each method routes through db.WithIdentityTx(identityID) so the migration-0032 RLS owner
// policy on aura.paused_states is active for the statement; the identity_id predicate is
// the primary correctness path and RLS is the backstop. The pause's identity_id is
// populated from its parent conversation by the 0032 trigger (the runner write-path is
// plan 05), so these owner filters are functional now. The base methods in store.go stay
// for the CLI/no-principal path; the AG-UI approval center calls these.

// ListPendingAllForIdentity is the owner-scoped ListPendingAll (APRV-01): every still-pending
// pause across ALL of identityID's conversations, in the same total FIFO order. limit<=0
// falls back to 100 (mirrors ListPendingAll).
func (s *Store) ListPendingAllForIdentity(ctx context.Context, identityID string, limit int) ([]Pending, error) {
	owner, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return nil, fmt.Errorf("list pending (all, identity): %w", err)
	}
	var lim int32 = 100
	if limit > 0 && limit <= math.MaxInt32 {
		lim = int32(limit)
	}
	var out []Pending
	txErr := db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		rows, lErr := q.ListAllPendingPausedStatesForIdentity(ctx, sqlc.ListAllPendingPausedStatesForIdentityParams{
			IdentityID: owner,
			Limit:      lim,
		})
		if lErr != nil {
			return fmt.Errorf("list pending (all conversations) for %s: %w", identityID, lErr)
		}
		out = make([]Pending, 0, len(rows))
		for _, r := range rows {
			out = append(out, fromRow(r))
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	return out, nil
}

// GetByTokenForIdentity fetches one unresolved pause scoped to identityID. Unknown,
// foreign, and already-resolved tokens remain indistinguishable as ErrPauseNotFound;
// a server-expired owned token returns ErrPauseExpired so HTTP can render 410.
func (s *Store) GetByTokenForIdentity(ctx context.Context, token, identityID string) (Pending, error) {
	id, err := db.ParseUUID("token", token)
	if err != nil {
		return Pending{}, fmt.Errorf("get paused state: %w", err)
	}
	owner, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return Pending{}, fmt.Errorf("get paused state: %w", err)
	}
	var pending Pending
	txErr := db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		row, gErr := q.GetPausedStateByTokenForIdentity(ctx, sqlc.GetPausedStateByTokenForIdentityParams{
			Token:      id,
			IdentityID: owner,
		})
		if gErr != nil {
			if errors.Is(gErr, pgx.ErrNoRows) {
				return fmt.Errorf("get paused state %s: %w", token, ErrPauseNotFound)
			}
			return fmt.Errorf("get paused state %s: %w", token, gErr)
		}
		if stateErr := resolvedStateError(row.ResumedAt.Valid, row.ResumedAnswer); stateErr != nil {
			return fmt.Errorf("get paused state %s: %w", token, stateErr)
		}
		pending = fromRow(row)
		return nil
	})
	if txErr != nil {
		return Pending{}, txErr
	}
	return pending, nil
}

// ClosedCall is a parked call that ended without completing: the record its pause token names,
// read as the call of one assistant turn, since call ids repeat across rounds (D20), with the
// state it ended in.
type ClosedCall struct {
	PauseToken, ToolCallID string
	AssistantSeq           int
	// Status is the record's state as toolapprovals spells it: a string, since that package's
	// tests import this one.
	Status string
}

// ListClosedToolApprovalCallsForIdentity returns the parked calls of one of identityID's
// conversations that ended declined, expired, not_run, cancelled or unknown, in the model's
// order. Owner-scoped like ListPendingAllForIdentity.
func (s *Store) ListClosedToolApprovalCallsForIdentity(ctx context.Context, conversationID, identityID string) ([]ClosedCall, error) {
	conv, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return nil, fmt.Errorf("list closed tool approvals: %w", err)
	}
	owner, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return nil, fmt.Errorf("list closed tool approvals: %w", err)
	}
	var calls []ClosedCall
	txErr := db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		rows, lErr := q.ListClosedToolApprovalCallsForIdentity(ctx, sqlc.ListClosedToolApprovalCallsForIdentityParams{
			ConversationID: conv,
			IdentityID:     owner,
		})
		if lErr != nil {
			return fmt.Errorf("list closed tool approvals for %s: %w", conversationID, lErr)
		}
		for _, r := range rows {
			calls = append(calls, ClosedCall{
				PauseToken: uuid.UUID(r.PauseToken.Bytes).String(), ToolCallID: r.ToolCallID, AssistantSeq: int(r.AssistantSeq),
				Status: r.Status,
			})
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	return calls, nil
}

// HasAcceptedTaskApprovalForIdentity reports whether the owner already accepted the message review
// of a task in this conversation, so a pass that would expire it leaves the review to the lapse,
// which activates it (decision 36 of docs/superpowers/plans/2026-11-05-scheduled-delivery-defaults-and-messages.md).
func (s *Store) HasAcceptedTaskApprovalForIdentity(ctx context.Context, conversationID, identityID, taskID string) (bool, error) {
	conv, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return false, fmt.Errorf("accepted task approval: %w", err)
	}
	owner, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return false, fmt.Errorf("accepted task approval: %w", err)
	}
	var accepted bool
	err = db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		var qErr error
		accepted, qErr = q.HasAcceptedTaskApprovalForIdentity(ctx, sqlc.HasAcceptedTaskApprovalForIdentityParams{
			ConversationID: conv, IdentityID: owner, TaskID: taskID,
		})
		return qErr
	})
	if err != nil {
		return false, fmt.Errorf("accepted task approval for %s: %w", conversationID, err)
	}
	return accepted, nil
}
