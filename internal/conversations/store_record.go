package conversations

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// Record returns the text delivered into the conversation under deliveryKey, "" when it is not there.
func (s *Store) Record(ctx context.Context, conversationID, deliveryKey string) (string, error) {
	id, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return "", fmt.Errorf("read record: %w", err)
	}
	var row sqlc.GetTurnByDeliveryKeyRow
	err = s.scoped(ctx, func(q *sqlc.Queries) error {
		var err error
		row, err = q.GetTurnByDeliveryKey(ctx, sqlc.GetTurnByDeliveryKeyParams{ConversationID: id, DeliveryKey: deliveryKey})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read record of %s: %w", conversationID, err)
	}
	if !row.ContentSidecarPath.Valid {
		return row.Content.String, nil
	}
	data, err := s.readTurnSidecar(conversationID, int(row.Seq))
	if err != nil {
		return "", fmt.Errorf("read record of %s: %w", conversationID, err)
	}
	return string(data), nil
}
