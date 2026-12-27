package conversations

import (
	"context"
	"errors"
	"fmt"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Kind values mirror the aura.conversations CHECK constraint.
const (
	KindChat = "chat"
	KindMain = "main"
)

// ErrMainConversation refuses a change the main chat does not take: rename, archive, delete,
// export-and-delete and edit.
var ErrMainConversation = errors.New("the main conversation cannot be renamed, archived, deleted or edited")

// EnsureMain returns identityID's main chat, making it the first time. Two first callers get the
// same one. Its model stays empty: a run takes the model in force, never this column.
func (s *Store) EnsureMain(ctx context.Context, identityID string) (Conversation, error) {
	owner, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return Conversation{}, fmt.Errorf("ensure main conversation: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Conversation{}, fmt.Errorf("ensure main conversation: mint id: %w", err)
	}
	var conv Conversation
	err = db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		row, gErr := q.GetMainConversationForIdentity(ctx, owner)
		if errors.Is(gErr, pgx.ErrNoRows) {
			if iErr := q.InsertMainConversation(ctx, sqlc.InsertMainConversationParams{
				ID: pgtype.UUID{Bytes: id, Valid: true}, IdentityID: owner,
			}); iErr != nil {
				return iErr
			}
			// A new statement sees the row whoever wrote it.
			row, gErr = q.GetMainConversationForIdentity(ctx, owner)
		}
		if gErr != nil {
			return gErr
		}
		conv = conversationFromRow(row)
		return nil
	})
	if err != nil {
		return Conversation{}, fmt.Errorf("ensure main conversation for %s: %w", identityID, err)
	}
	return conv, nil
}

// refusedAsMain says why a change touched no row when that row is the main chat. A row the caller
// cannot see is not a main chat to them, so a foreign id still reads as not owned.
func refusedAsMain(ctx context.Context, q *sqlc.Queries, id pgtype.UUID, changed int64) error {
	if changed > 0 {
		return nil
	}
	main, err := q.IsMainConversation(ctx, id)
	if err != nil {
		return err
	}
	if main {
		return ErrMainConversation
	}
	return nil
}
