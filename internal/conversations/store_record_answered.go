package conversations

import (
	"context"
	"fmt"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// RecordIsAnswered reports that the record stored under deliveryKey is in the conversation and that
// Aura answered it, with no message of the person and no other record in between: an answer to those
// is not one to the record.
func (s *Store) RecordIsAnswered(ctx context.Context, conversationID, deliveryKey string) (bool, error) {
	id, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return false, fmt.Errorf("record is answered: %w", err)
	}
	var answered bool
	if err := s.scoped(ctx, func(q *sqlc.Queries) error {
		var err error
		answered, err = q.RecordIsAnswered(ctx, sqlc.RecordIsAnsweredParams{ConversationID: id, DeliveryKey: deliveryKey})
		return err
	}); err != nil {
		return false, fmt.Errorf("record is answered: %w", err)
	}
	return answered, nil
}
