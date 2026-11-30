package conversations

// The marks a turn carries for display, kept off the model's history rebuild: the model reads
// each marked turn's text, the cockpit and a share read the mark. The marks are read on their
// own and joined to the display rebuild by the seq of the turn behind each message.

import (
	"context"
	"fmt"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/jackc/pgx/v5/pgtype"
)

// InterruptedReason is why a round ended with no answer (migration 0164), a code from a bounded
// vocabulary the column's CHECK enforces. "" is an ordinary turn.
type InterruptedReason string

// The reason codes, one per error class the runner tells apart.
const (
	InterruptedStopped     InterruptedReason = "stopped"
	InterruptedTimeout     InterruptedReason = "timeout"
	InterruptedUnavailable InterruptedReason = "unavailable"
	InterruptedPermission  InterruptedReason = "permission"
	InterruptedInvalid     InterruptedReason = "invalid"
	InterruptedInternal    InterruptedReason = "internal"
)

// InterruptedTurn is the assistant turn a round wrote when it ended with no answer.
type InterruptedTurn struct {
	Seq    int
	Reason InterruptedReason
}

// ListHeldToolTurns returns the seq of every tool turn that answers a call that never ran
// (migration 0163), in seq order.
func (s *Store) ListHeldToolTurns(ctx context.Context, conversationID string) ([]int, error) {
	rows, err := listConversationRows(ctx, s, "held tool turns", conversationID, (*sqlc.Queries).ListHeldToolTurns)
	if err != nil {
		return nil, err
	}
	seqs := make([]int, len(rows))
	for i, seq := range rows {
		seqs[i] = int(seq)
	}
	return seqs, nil
}

// ListInterruptedTurns returns every assistant turn written for a round that ended with no
// answer, with its reason code (migration 0164), in seq order. A turn that predates the column
// is not returned: its reason survives only in its text, which is never parsed.
func (s *Store) ListInterruptedTurns(ctx context.Context, conversationID string) ([]InterruptedTurn, error) {
	rows, err := listConversationRows(ctx, s, "interrupted turns", conversationID, (*sqlc.Queries).ListInterruptedTurns)
	if err != nil {
		return nil, err
	}
	out := make([]InterruptedTurn, len(rows))
	for i, r := range rows {
		out[i] = InterruptedTurn{Seq: int(r.Seq), Reason: InterruptedReason(r.InterruptedReason)}
	}
	return out, nil
}

// LoadBranchHistory is the raw history of one path (loadBranchDisplayTurns), with the reason code
// of every interrupted round on it keyed by the index of its message: a share shows the reason in
// its reader's language from the code, where the model reads the text. A failed read of the codes
// fails the whole load, unlike the cockpit snapshot that serves the text without them, because a
// share is frozen when it is made and would keep the English line with nobody told.
func (s *Store) LoadBranchHistory(ctx context.Context, conversationID string, leafSeq int) ([]llm.Message, map[int]string, error) {
	turns, err := s.loadBranchDisplayTurns(ctx, conversationID, leafSeq)
	if err != nil {
		return nil, nil, err
	}
	interrupted, err := s.ListInterruptedTurns(ctx, conversationID)
	if err != nil {
		return nil, nil, err
	}
	return DisplayMessages(turns), interruptedByIndex(turns, interrupted), nil
}

// interruptedByIndex keys each mark's reason code by the index of the assistant message rebuilt
// from the marked turn.
func interruptedByIndex(turns []DisplayTurn, marks []InterruptedTurn) map[int]string {
	codes := make(map[int]string, len(marks))
	for _, mark := range marks {
		for i, turn := range turns {
			if turn.SourceSeq() == mark.Seq && turn.Message.Role == llm.RoleAssistant {
				codes[i] = string(mark.Reason)
			}
		}
	}
	return codes
}

// listConversationRows runs one display-only read over a conversation, in the identity-scoped
// transaction every such read uses.
func listConversationRows[T any](ctx context.Context, s *Store, what, conversationID string,
	read func(*sqlc.Queries, context.Context, pgtype.UUID) ([]T, error)) ([]T, error) {
	id, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", what, err)
	}
	var rows []T
	if err := s.scoped(ctx, func(q *sqlc.Queries) error {
		listed, lErr := read(q, ctx, id)
		if lErr != nil {
			return fmt.Errorf("list %s %s: %w", what, conversationID, lErr)
		}
		rows = listed
		return nil
	}); err != nil {
		return nil, err
	}
	return rows, nil
}
