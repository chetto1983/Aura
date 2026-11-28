package conversations

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// PathTurn is one turn of a path as a parked turn's checks read it: what it is, which call a
// tool turn answers, which calls an assistant turn makes, and when it was written.
type PathTurn struct {
	Seq        int
	Role       string
	ToolCallID string
	Calls      []string
	CreatedAt  time.Time
}

// PathAfter reads the path that ends at leafSeq (<= 0: the turn written last) and returns the
// turn anchorSeq and the turns after it on that path. onPath is false when the path does not
// pass through anchorSeq; the anchor is then read from its own path, and nothing follows it.
func (s *Store) PathAfter(ctx context.Context, conversationID string, leafSeq, anchorSeq int) (anchor PathTurn, after []PathTurn, onPath bool, err error) {
	if leafSeq <= 0 {
		if leafSeq, err = s.LatestTurnSeq(ctx, conversationID); err != nil {
			return PathTurn{}, nil, false, err
		}
	}
	path, err := s.pathTurns(ctx, conversationID, leafSeq)
	if err != nil {
		return PathTurn{}, nil, false, err
	}
	for i, t := range path {
		if t.Seq == anchorSeq {
			return t, path[i+1:], true, nil
		}
	}
	own, err := s.pathTurns(ctx, conversationID, anchorSeq)
	if err != nil {
		return PathTurn{}, nil, false, err
	}
	if len(own) == 0 || own[len(own)-1].Seq != anchorSeq {
		return PathTurn{}, nil, false, fmt.Errorf("path after seq %d of %s: %w", anchorSeq, conversationID, ErrTurnNotFound)
	}
	return own[len(own)-1], nil, false, nil
}

func (s *Store) pathTurns(ctx context.Context, conversationID string, leafSeq int) ([]PathTurn, error) {
	id, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return nil, fmt.Errorf("path turns: %w", err)
	}
	if leafSeq <= 0 || leafSeq > math.MaxInt32 {
		return nil, nil
	}
	var rows []sqlc.ListTurnsByBranchPathRow
	if err := s.scoped(ctx, func(q *sqlc.Queries) error {
		rows, err = q.ListTurnsByBranchPath(ctx, sqlc.ListTurnsByBranchPathParams{ConversationID: id, Seq: int32(leafSeq)})
		return err
	}); err != nil {
		return nil, fmt.Errorf("path turns %s leaf %d: %w", conversationID, leafSeq, err)
	}
	out := make([]PathTurn, 0, len(rows))
	for _, r := range rows {
		t := PathTurn{Seq: int(r.Seq), Role: r.Role, ToolCallID: r.ToolCallID.String, CreatedAt: r.CreatedAt.Time}
		if len(r.ToolCalls) > 0 {
			calls, err := decodeToolCalls(r.ToolCalls)
			if err != nil {
				return nil, fmt.Errorf("path turns %s seq %d: decode tool_calls: %w", conversationID, r.Seq, err)
			}
			for _, c := range calls {
				t.Calls = append(t.Calls, c.ID)
			}
		}
		out = append(out, t)
	}
	return out, nil
}
