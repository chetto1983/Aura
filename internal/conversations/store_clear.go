package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/jackc/pgx/v5"
)

// Clear makes the model start afresh in the conversation: no run reads a turn stored so far, whichever
// branch it goes on from. The turns stay for the person. It returns the turn the clear stands after, 0
// in a conversation with none, which has nothing to forget. The caller holds the conversation's run lock.
func (s *Store) Clear(ctx context.Context, conversationID string) (int, error) {
	id, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return 0, fmt.Errorf("clear conversation: %w", err)
	}
	var seq int32
	err = s.scoped(ctx, func(q *sqlc.Queries) error {
		var qErr error
		seq, qErr = q.ClearConversation(ctx, id)
		return qErr
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("clear conversation %s: %w", conversationID, err)
	}
	return int(seq), nil
}

// clearLine finds where a walk from a branch's leaf to its root meets the last /clear.
type clearLine struct {
	// seq is the turn the clear stands after, 0 for none.
	seq int32
	// asked: the walk has met a message of the person's.
	asked bool
	// question: the walk is inside another answer, whose question can be older than the clear.
	question bool
}

// stopsAt says that the model reads neither turn nor what is before it. The one turn before the clear it
// may read is the question of an answer asked again since: the anchor of that answer
// (dropEmptyAssistantTurns) is met before any message of the person's, and is itself after the clear.
func (l *clearLine) stopsAt(turn Turn) bool {
	if turn.Seq > int(l.seq) {
		l.question = l.question || !l.asked && isEmptyAssistantTurn(turn)
	} else if !l.question {
		return true
	}
	if turn.Role == llm.RoleUser {
		l.asked, l.question = true, false
	}
	return false
}

// clearedSeqFromMetadata is the turn the last /clear stands after, 0 for none.
func clearedSeqFromMetadata(raw []byte) int {
	var meta struct {
		Cleared struct {
			Seq int `json:"seq"`
		} `json:"cleared"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &meta) != nil {
		return 0
	}
	return meta.Cleared.Seq
}
