package conversations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/secret"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	defaultProjectionPageSize = 100
	maxProjectionPageSize     = 1000
)

// ProjectionCursor is the stable PostgreSQL source position used by replay and
// reconciliation. ConversationID and Seq are ordered together.
type ProjectionCursor struct {
	ConversationID string
	Seq            int
}

// ProjectionTurn is the searchable, reasoning-free projection of one
// authoritative PostgreSQL conversation turn.
type ProjectionTurn struct {
	IdentityID     string
	ConversationID string
	Seq            int
	Role           string
	Content        string
	ContentHash    string
	OccurredAt     time.Time
	SourceRef      string
	// Decision is the turn's routing metadata (migration 0137): how its effort was decided
	// and under which context, route and policy. Never reasoning text.
	Decision TurnDecision
}

// ProjectionTombstone is an authoritative soft-deletion marker. Hard-deleted
// rows are detected by graph pruning against a complete source replay.
type ProjectionTombstone struct {
	IdentityID     string
	ConversationID string
	DeletedAt      time.Time
}

func projectionTurnEligible(role, content, toolCallID string, toolCalls []byte) bool {
	if role != "user" && role != "assistant" {
		return false
	}
	return strings.TrimSpace(content) != "" && strings.TrimSpace(toolCallID) == "" && len(toolCalls) == 0
}

// ListProjectionTurns reads one stable page of the identity's eligible authoritative turns.
// It is deliberately independent of SearchConversationTurns: projection must
// include sidecar-backed content and has no user query to rank against.
func (s *Store) ListProjectionTurns(
	ctx context.Context,
	identityID string,
	after ProjectionCursor,
	limit int,
) ([]ProjectionTurn, ProjectionCursor, error) {
	return s.listProjectionTurns(ctx, identityID, after, limit, projectionTurnsSelect+projectionTurnsOrder)
}

// ListConversationProjectionTurns is ListProjectionTurns bounded to one conversation's turns
// after afterSeq.
func (s *Store) ListConversationProjectionTurns(
	ctx context.Context,
	identityID, conversationID string,
	afterSeq, limit int,
) ([]ProjectionTurn, ProjectionCursor, error) {
	after := ProjectionCursor{ConversationID: conversationID, Seq: afterSeq}
	conversationUUID, err := db.ParseUUID("conversation_id", conversationID)
	if err != nil {
		return nil, after, fmt.Errorf("list conversation projection turns: %w", err)
	}
	return s.listProjectionTurns(ctx, identityID, after, limit,
		projectionTurnsSelect+projectionConversationBound+projectionTurnsOrder, conversationUUID)
}

// The reads share one statement body. The trim takes the ASCII whitespace strings.TrimSpace
// takes, so a row of "\n" is not read only for Go to drop it, which would leave a head above
// where a read ends (2026-12-26). The conversation bound is a statement of its
// own, not a NULL-able parameter: under a generic plan `($5 IS NULL OR id = $5)` scanned
// every turn in the table, measured with EXPLAIN (GENERIC_PLAN) on PostgreSQL 18
// (prd.md §10, 2026-12-11), while `id = $5 AND seq > $3` is a primary-key range.
const (
	projectionTurnsRows = `
  FROM aura.conversation_turns AS t
  JOIN aura.conversations AS c ON c.id = t.conversation_id
 WHERE c.identity_id = $1
   AND c.status <> 'deleted'
   AND t.role IN ('user', 'assistant')
   AND t.tool_call_id IS NULL
   AND t.tool_calls IS NULL
   AND (NULLIF(BTRIM(t.content, E' \t\n\r\f' || chr(11)), '') IS NOT NULL OR t.content_sidecar_path IS NOT NULL)`
	projectionTurnsSelect = `
SELECT c.identity_id::text, t.conversation_id::text, t.seq, t.role,
       COALESCE(t.content, ''), COALESCE(t.content_sidecar_path, ''), t.created_at,
       t.recall_context_key, t.reasoning_effort, t.reasoning_effort_requested,
       t.reasoning_effort_source, t.reasoning_effort_route_key,
       t.reasoning_effort_policy_version, t.reasoning_effort_origin_ref` + projectionTurnsRows + `
   AND (t.conversation_id::text > $2 OR
        (t.conversation_id::text = $2 AND t.seq > $3))`
	projectionConversationBound = `
   AND t.conversation_id = $5 AND t.seq > $3`
	projectionTurnsOrder = `
 ORDER BY t.conversation_id::text, t.seq
 LIMIT $4`
)

func (s *Store) listProjectionTurns(
	ctx context.Context,
	identityID string,
	after ProjectionCursor,
	limit int,
	query string,
	bound ...any,
) ([]ProjectionTurn, ProjectionCursor, error) {
	identityUUID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return nil, after, fmt.Errorf("list projection turns: %w", err)
	}
	if s == nil || s.pool == nil {
		return nil, after, fmt.Errorf("list projection turns: store is not initialized")
	}
	limit = projectionPageSize(limit)
	out := make([]ProjectionTurn, 0, limit)
	next := after
	err = db.WithIdentityTxRaw(ctx, s.pool, identityID, func(tx pgx.Tx) error {
		args := append([]any{identityUUID, after.ConversationID, after.Seq, limit}, bound...)
		rows, queryErr := tx.Query(ctx, query, args...)
		if queryErr != nil {
			return fmt.Errorf("query projection turns: %w", queryErr)
		}
		defer rows.Close()
		for rows.Next() {
			var identity, conversationID, role, content, sidecarPath string
			var seq int
			var occurredAt time.Time
			var key, effort, requested, source, route, policy, origin pgtype.Text
			if scanErr := rows.Scan(&identity, &conversationID, &seq, &role, &content, &sidecarPath, &occurredAt,
				&key, &effort, &requested, &source, &route, &policy, &origin); scanErr != nil {
				return fmt.Errorf("scan projection turn: %w", scanErr)
			}
			next = ProjectionCursor{ConversationID: conversationID, Seq: seq}
			if sidecarPath != "" {
				data, readErr := s.readTurnSidecarReserved(conversationID, seq, maxManagedSidecarBytes, nil)
				if readErr != nil {
					return fmt.Errorf("read projection sidecar %s seq %d: %w", conversationID, seq, readErr)
				}
				content = string(data)
			}
			content = db.PostgresTextSafe(secret.RedactConfigured(content))
			if !projectionTurnEligible(role, content, "", nil) {
				continue
			}
			out = append(out, ProjectionTurn{
				IdentityID:     identity,
				ConversationID: conversationID,
				Seq:            seq,
				Role:           role,
				Content:        content,
				ContentHash:    projectionContentHash(content),
				OccurredAt:     occurredAt.UTC(),
				SourceRef:      projectionSourceRef(conversationID, seq),
				Decision:       turnDecisionFromColumns(key, effort, requested, source, route, policy, origin),
			})
		}
		return rows.Err()
	})
	if err != nil {
		return nil, after, err
	}
	return out, next, nil
}

// ListProjectionHeads answers, for each of the identity's live conversations, the highest seq
// among the rows the projection reads. A conversation with none of them is absent. The minute
// reconcile compares it with what the projector read, so a conversation nobody wrote to costs
// this row and nothing else: 8.9 ms for the 2,439 turns of the largest identity on the
// 2026-12-26 stack (`docs/superpowers/verification/2026-12-26-idle-cost.md`).
func (s *Store) ListProjectionHeads(ctx context.Context, identityID string) (map[string]int, error) {
	identityUUID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return nil, fmt.Errorf("list projection heads: %w", err)
	}
	if s == nil || s.pool == nil {
		return nil, fmt.Errorf("list projection heads: store is not initialized")
	}
	heads := make(map[string]int)
	err = db.WithIdentityTxRaw(ctx, s.pool, identityID, func(tx pgx.Tx) error {
		rows, queryErr := tx.Query(ctx,
			"SELECT t.conversation_id::text, max(t.seq)"+projectionTurnsRows+" GROUP BY t.conversation_id",
			identityUUID)
		if queryErr != nil {
			return fmt.Errorf("query projection heads: %w", queryErr)
		}
		defer rows.Close()
		for rows.Next() {
			var conversationID string
			var head int
			if scanErr := rows.Scan(&conversationID, &head); scanErr != nil {
				return fmt.Errorf("scan projection head: %w", scanErr)
			}
			heads[conversationID] = head
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return heads, nil
}

// ListProjectionTombstones reads deleted conversations in stable ID order.
func (s *Store) ListProjectionTombstones(
	ctx context.Context,
	identityID, afterConversationID string,
	limit int,
) ([]ProjectionTombstone, string, error) {
	identityUUID, err := db.ParseUUID("identity_id", identityID)
	if err != nil {
		return nil, afterConversationID, fmt.Errorf("list projection tombstones: %w", err)
	}
	if s == nil || s.pool == nil {
		return nil, afterConversationID, fmt.Errorf("list projection tombstones: store is not initialized")
	}
	limit = projectionPageSize(limit)
	out := make([]ProjectionTombstone, 0, limit)
	next := afterConversationID
	err = db.WithIdentityTxRaw(ctx, s.pool, identityID, func(tx pgx.Tx) error {
		rows, queryErr := tx.Query(ctx, `
SELECT identity_id::text, id::text, last_active_at
  FROM aura.conversations
 WHERE identity_id = $1
   AND status = 'deleted'
   AND id::text > $2
 ORDER BY id::text
 LIMIT $3`, identityUUID, afterConversationID, limit)
		if queryErr != nil {
			return fmt.Errorf("query projection tombstones: %w", queryErr)
		}
		defer rows.Close()
		for rows.Next() {
			var tombstone ProjectionTombstone
			if scanErr := rows.Scan(&tombstone.IdentityID, &tombstone.ConversationID, &tombstone.DeletedAt); scanErr != nil {
				return fmt.Errorf("scan projection tombstone: %w", scanErr)
			}
			tombstone.DeletedAt = tombstone.DeletedAt.UTC()
			next = tombstone.ConversationID
			out = append(out, tombstone)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, afterConversationID, err
	}
	return out, next, nil
}

func projectionPageSize(limit int) int {
	if limit <= 0 {
		return defaultProjectionPageSize
	}
	return min(limit, maxProjectionPageSize)
}

func projectionContentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func projectionSourceRef(conversationID string, seq int) string {
	return fmt.Sprintf("postgres://aura/conversations/%s/turns/%d", conversationID, seq)
}
