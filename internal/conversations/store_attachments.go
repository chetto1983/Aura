package conversations

// What a turn was sent with, read back for display.
//
// Deliberately a sibling of TurnReasoning rather than a field on Turn/llm.Message, for the
// same reason: the history rebuild must stay structurally incapable of carrying it into the
// model context. An attachment reaches the model as projected CONTENT (an image part, a
// document in scope), never as a list of ids in the prompt.
//
// It exists because nothing recorded the link. The asset carried a thread_id and the turn
// carried nothing, so the web client could only zip assets onto user turns by POSITION --
// the Nth asset onto the Nth user turn -- which put an image sent with the third message
// against the first (measured 2026-09-03, migration 0116).

import (
	"context"
	"fmt"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// TurnAttachments is one turn's attachment id list. Only turns that carry attachments are
// returned at all, so an empty IDs slice never occurs here — the absence of a row is how
// "sent with nothing" is expressed.
type TurnAttachments struct {
	Seq int
	IDs []string
}

// ListTurnAttachments returns the attachment ids of every turn that has any, in seq order,
// over the same conversation-wide scope LoadDisplayTurns reads.
//
// The caller pairs by Seq, never by the row's position in this slice: rows are sparse (only
// turns that carry attachments), so matching the k-th row to the k-th user message would
// reproduce the very bug the column was added to end.
func (s *Store) ListTurnAttachments(ctx context.Context, conversationID string) ([]TurnAttachments, error) {
	id, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return nil, fmt.Errorf("list turn attachments: %w", err)
	}
	var rows []sqlc.ListUserTurnAttachmentsRow
	if err := s.scoped(ctx, func(q *sqlc.Queries) error {
		listed, lErr := q.ListUserTurnAttachments(ctx, id)
		if lErr != nil {
			return fmt.Errorf("list turn attachments %s: %w", conversationID, lErr)
		}
		rows = listed
		return nil
	}); err != nil {
		return nil, err
	}
	out := make([]TurnAttachments, 0, len(rows))
	for _, r := range rows {
		ids := uuidStrings(r.AttachmentIds)
		if len(ids) == 0 {
			continue
		}
		out = append(out, TurnAttachments{Seq: int(r.Seq), IDs: ids})
	}
	return out, nil
}

// ListHeldToolTurns returns the seq of every tool turn that answers a call held behind a
// parked one (migration 0163), in seq order. Like the attachments it is a display-only read
// off the history rebuild: the model reads the turn's text, the cockpit reads the flag.
func (s *Store) ListHeldToolTurns(ctx context.Context, conversationID string) ([]int, error) {
	id, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return nil, fmt.Errorf("list held tool turns: %w", err)
	}
	var rows []int32
	if err := s.scoped(ctx, func(q *sqlc.Queries) error {
		listed, lErr := q.ListHeldToolTurns(ctx, id)
		if lErr != nil {
			return fmt.Errorf("list held tool turns %s: %w", conversationID, lErr)
		}
		rows = listed
		return nil
	}); err != nil {
		return nil, err
	}
	seqs := make([]int, len(rows))
	for i, seq := range rows {
		seqs[i] = int(seq)
	}
	return seqs, nil
}
