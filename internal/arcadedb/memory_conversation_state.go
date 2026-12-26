package arcadedb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// turnProjectionHash sums every field a turn is written with, so a replay can tell a turn the
// graph already holds from one it must write again. A DATETIME comes back at millisecond
// precision, so the hash is compared, never the fields.
func turnProjectionHash(turn ConversationTurnProjection) string {
	d := turn.Decision
	fields := []string{
		strconv.Itoa(turn.Seq), turn.Role, turn.Content, turn.ContentHash,
		turn.OccurredAt.UTC().Format(time.RFC3339Nano), turn.SourceRef,
		d.ContextKey, d.Effort, d.EffortRequested, d.EffortSource, d.RouteKey, d.PolicyVersion, d.OriginRef,
	}
	sum := sha256.Sum256([]byte(strings.Join(fields, "\x00")))
	return hex.EncodeToString(sum[:])
}

type storedTurnState struct {
	hash            string
	linked, ordered bool
	deleted         bool
}

// turnStates is a conversation's turns as the graph holds them, and its lowest seq, the one
// turn with no NEXT_TURN coming in.
type turnStates struct {
	turns  map[int]storedTurnState
	lowest int
}

func (c *Client) storedTurnStates(ctx context.Context, projection ConversationProjection) (turnStates, error) {
	rows, err := c.Query(ctx, storedTurnStateStatement, map[string]any{
		"identity_id": projection.IdentityID, "conversation_id": projection.ConversationID,
	})
	if err != nil {
		return turnStates{}, fmt.Errorf("arcadedb: read stored conversation turns: %w", err)
	}
	states := turnStates{turns: make(map[int]storedTurnState, len(rows)), lowest: -1}
	lower := func(seq int) {
		if states.lowest < 0 || seq < states.lowest {
			states.lowest = seq
		}
	}
	for _, row := range rows {
		seq := int(rowInt(row, "turn_seq"))
		lower(seq)
		states.turns[seq] = storedTurnState{
			hash:    rowString(row, "projection_hash"),
			linked:  rowInt(row, "linked") > 0,
			ordered: rowInt(row, "ordered") > 0,
			deleted: row["deleted_at"] != nil,
		}
	}
	for _, turn := range projection.Turns {
		lower(turn.Seq)
	}
	return states, nil
}

// current reports whether the graph holds turn exactly as writing it would leave it.
func (s turnStates) current(turn ConversationTurnProjection, hash string) bool {
	stored, ok := s.turns[turn.Seq]
	return ok && stored.hash == hash && stored.linked && !stored.deleted &&
		(stored.ordered || turn.Seq == s.lowest)
}
