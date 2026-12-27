package arcadedb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/redact"
)

// storedTurnStateStatement reads what a replay compares each turn with: the hash of the fields
// it was written with, its incoming edges, and its deletion mark.
const storedTurnStateStatement = "SELECT turn_seq, projection_hash, in('" + hasTurnEdgeType + "').size() AS linked," +
	" in('" + nextTurnEdgeType + "').turn_seq AS predecessors, deleted_at FROM " + conversationTurnType +
	" WHERE identity_id = :identity_id AND conversation_id = :conversation_id"

// unlinkedTracesStatement names the conversation's traces still missing their INITIATED_BY: the
// trace's own attempt finds no turn when it lands first, and a link the projector tried can fail.
const unlinkedTracesStatement = "SELECT turn_seq FROM " + reasoningTraceType +
	" WHERE identity_id = :identity_id AND conversation_id = :conversation_id" +
	" AND out('INITIATED_BY').size() = 0"

// turnProjectionHash sums the whole turn, so a field added to it is compared too. A DATETIME
// comes back at millisecond precision, so the hash is compared, never the fields.
func turnProjectionHash(turn ConversationTurnProjection) string {
	raw, _ := json.Marshal(turn)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type storedTurnState struct {
	hash         string
	linked       bool
	predecessors []int
	deleted      bool
}

// turnStates is a conversation's turns as the graph holds them, and every seq known to it or to
// the projection, in order: the NEXT_TURN into a turn comes from the seq just below it.
type turnStates struct {
	turns map[int]storedTurnState
	seqs  []int
}

func (c *Client) storedTurnStates(ctx context.Context, projection ConversationProjection) (turnStates, error) {
	rows, err := c.Query(ctx, storedTurnStateStatement, map[string]any{
		"identity_id": projection.IdentityID, "conversation_id": projection.ConversationID,
	})
	if err != nil {
		return turnStates{}, fmt.Errorf("arcadedb: read stored conversation turns: %w", err)
	}
	states := turnStates{turns: make(map[int]storedTurnState, len(rows))}
	for _, row := range rows {
		seq := int(rowInt(row, "turn_seq"))
		state := storedTurnState{
			hash:    rowString(row, "projection_hash"),
			linked:  rowInt(row, "linked") > 0,
			deleted: row["deleted_at"] != nil,
		}
		if list, ok := row["predecessors"].([]any); ok {
			for _, p := range list {
				state.predecessors = append(state.predecessors, int(anyInt(p)))
			}
		}
		states.turns[seq] = state
		states.seqs = append(states.seqs, seq)
	}
	for _, turn := range projection.Turns {
		states.seqs = append(states.seqs, turn.Seq)
	}
	slices.Sort(states.seqs)
	states.seqs = slices.Compact(states.seqs)
	return states, nil
}

// current reports whether the graph holds turn exactly as writing it would leave it.
func (s turnStates) current(turn ConversationTurnProjection, hash string) bool {
	stored, ok := s.turns[turn.Seq]
	if !ok || stored.hash != hash || !stored.linked || stored.deleted {
		return false
	}
	at, _ := slices.BinarySearch(s.seqs, turn.Seq)
	return at == 0 || slices.Contains(stored.predecessors, s.seqs[at-1])
}

// unlinkedTraces names the turns whose trace still lacks its INITIATED_BY. An error, which a
// database without the reasoning schema answers, means none, as the link statement treats it.
func (c *Client) unlinkedTraces(ctx context.Context, projection ConversationProjection) map[int]bool {
	rows, err := c.Query(ctx, unlinkedTracesStatement, map[string]any{
		"identity_id": projection.IdentityID, "conversation_id": projection.ConversationID,
	})
	if err != nil {
		slog.Warn("conversation projection could not read its unlinked reasoning traces",
			"conversation_id", redact.Line(projection.ConversationID), "err", redact.Line(err.Error()))
		return nil
	}
	seqs := make(map[int]bool, len(rows))
	for _, row := range rows {
		seqs[int(rowInt(row, "turn_seq"))] = true
	}
	return seqs
}

const storedConversationStatement = "SELECT source_ref, projected_through_seq FROM " + conversationVertexType +
	" WHERE identity_id = :identity_id AND conversation_id = :conversation_id"

type storedConversationState struct {
	exists    bool
	sourceRef string
	watermark int
}

func (c *Client) storedConversation(ctx context.Context, projection ConversationProjection) (storedConversationState, error) {
	rows, err := c.Query(ctx, storedConversationStatement, map[string]any{
		"identity_id": projection.IdentityID, "conversation_id": projection.ConversationID,
	})
	if err != nil {
		return storedConversationState{}, fmt.Errorf("arcadedb: read stored conversation: %w", err)
	}
	if len(rows) == 0 {
		return storedConversationState{}, nil
	}
	return storedConversationState{
		exists:    true,
		sourceRef: rowString(rows[0], "source_ref"),
		watermark: int(rowInt(rows[0], "projected_through_seq")),
	}, nil
}

// current reports whether the conversation vertex holds what its upsert would write, the time
// of the last write aside.
func (s storedConversationState) current(projection ConversationProjection) bool {
	return s.exists && s.sourceRef == conversationSourceRef(projection.ConversationID)
}

// upsertConversation stamps projection_updated_at: the last time a replay wrote to it.
func (c *Client) upsertConversation(ctx context.Context, projection ConversationProjection) error {
	if _, err := c.Command(ctx, upsertConversationProjectionStatement, map[string]any{
		"identity_id":           projection.IdentityID,
		"conversation_id":       projection.ConversationID,
		"source_ref":            conversationSourceRef(projection.ConversationID),
		"projection_updated_at": time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return fmt.Errorf("arcadedb: upsert conversation projection: %w", err)
	}
	return nil
}
