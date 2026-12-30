package conversations

import (
	"context"
	"fmt"
	"math"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// SeeForIdentity records seq as the last turn the person had on screen, only when identityID owns
// the conversation. It never goes back, for a device that reports late, nor past the last turn
// written, which would hide the next one. Returns rows-affected (0 = not owned).
func (s *Store) SeeForIdentity(ctx context.Context, conversationID, identityID string, seq int) (int64, error) {
	id, err := db.ParseUUID("id", conversationID)
	if err != nil {
		return 0, fmt.Errorf("see conversation: %w", err)
	}
	owner, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return 0, fmt.Errorf("see conversation: %w", err)
	}
	var affected int64
	err = db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		affected, err = q.SeeConversationForIdentity(ctx, sqlc.SeeConversationForIdentityParams{
			ID: id, IdentityID: owner, Seq: int32(min(seq, math.MaxInt32)),
		})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("see conversation %s: %w", conversationID, err)
	}
	return affected, nil
}
