package askuser

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// RewriteCardTx puts the card of a message its operator edited, and the question that repeats it,
// on a pause still waiting, in the caller's transaction: what stays on record is what they accepted.
func (s *Store) RewriteCardTx(ctx context.Context, q *sqlc.Queries, token, question string, card approvaltext.Presentation) error {
	id, err := db.ParseUUID("token", token)
	if err != nil {
		return fmt.Errorf("rewrite card: %w", err)
	}
	presentation, err := json.Marshal(card)
	if err != nil {
		return fmt.Errorf("rewrite card %s: %w", token, err)
	}
	n, err := q.RewritePausedStateCard(ctx, sqlc.RewritePausedStateCardParams{Token: id, Question: question, Presentation: presentation})
	if err != nil {
		return fmt.Errorf("rewrite card %s: %w", token, err)
	}
	if n == 0 {
		return fmt.Errorf("rewrite card %s: %w", token, ErrPauseNotFound)
	}
	return nil
}
