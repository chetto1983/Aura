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

	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// TurnAttachments is one turn's attachment id list. Only turns that carry attachments are
// returned at all, so an empty IDs slice never occurs here — the absence of a row is how
// "sent with nothing" is expressed.
type TurnAttachments struct {
	Seq int
	IDs []string
}

// ListTurnAttachments returns the attachment ids of every turn of the span that has any, in seq order,
// over the same conversation-wide scope LoadDisplayTurns reads.
//
// The caller pairs by Seq, never by the row's position in this slice: rows are sparse (only
// turns that carry attachments), so matching the k-th row to the k-th user message would
// reproduce the very bug the column was added to end.
func (s *Store) ListTurnAttachments(ctx context.Context, conversationID string, span SeqSpan) ([]TurnAttachments, error) {
	from, before := span.bounds()
	rows, err := listConversationRows(ctx, s, "turn attachments", conversationID,
		func(q *sqlc.Queries, ctx context.Context, id pgtype.UUID) ([]sqlc.ListUserTurnAttachmentsRow, error) {
			return q.ListUserTurnAttachments(ctx, sqlc.ListUserTurnAttachmentsParams{ConversationID: id, FromSeq: from, BeforeSeq: before})
		})
	if err != nil {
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
