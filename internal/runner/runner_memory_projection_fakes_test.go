package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
)

// pageProjectionTurns pages the way the store does: ordered by conversation id then seq,
// after the cursor, and bounded to one conversation when conversationID is set.
func pageProjectionTurns(
	turns []conversations.ProjectionTurn,
	identityID, conversationID string,
	after conversations.ProjectionCursor,
	limit int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor) {
	ordered := slices.Clone(turns)
	slices.SortStableFunc(ordered, func(a, b conversations.ProjectionTurn) int {
		if c := strings.Compare(a.ConversationID, b.ConversationID); c != 0 {
			return c
		}
		return a.Seq - b.Seq
	})
	out := make([]conversations.ProjectionTurn, 0, min(limit, len(ordered)))
	next := after
	for _, turn := range ordered {
		if turn.IdentityID != identityID || (conversationID != "" && turn.ConversationID != conversationID) ||
			turn.ConversationID < after.ConversationID ||
			(turn.ConversationID == after.ConversationID && turn.Seq <= after.Seq) {
			continue
		}
		if len(out) == limit {
			break
		}
		out = append(out, turn)
		next = conversations.ProjectionCursor{ConversationID: turn.ConversationID, Seq: turn.Seq}
	}
	return out, next
}

// projectionHeads answers what the store's grouped query does: each conversation's highest
// seq among the turns a read would return.
func projectionHeads(turns []conversations.ProjectionTurn, identityID string) map[string]int {
	heads := make(map[string]int)
	for _, turn := range turns {
		if turn.IdentityID == identityID {
			heads[turn.ConversationID] = max(heads[turn.ConversationID], turn.Seq)
		}
	}
	return heads
}

func testProjectionTurn(seq int, content string) conversations.ProjectionTurn {
	sum := sha256.Sum256([]byte(content))
	return conversations.ProjectionTurn{
		IdentityID: "identity-a", ConversationID: "conversation-1", Seq: seq,
		Role: "user", Content: content, ContentHash: hex.EncodeToString(sum[:]),
		OccurredAt: time.Date(2026, 8, 31, 12, seq, 0, 0, time.UTC),
		SourceRef:  "postgres://conversation/conversation-1/turn/" + strconv.Itoa(seq),
	}
}

type tracerProjectionSource struct {
	turns []conversations.ProjectionTurn
}

func (s tracerProjectionSource) ListProjectionTurns(
	_ context.Context,
	identityID string,
	after conversations.ProjectionCursor,
	limit int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	turns, next := pageProjectionTurns(s.turns, identityID, "", after, limit)
	return turns, next, nil
}

func (s tracerProjectionSource) ListConversationProjectionTurns(
	_ context.Context,
	identityID, conversationID string,
	afterSeq, limit int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	after := conversations.ProjectionCursor{ConversationID: conversationID, Seq: afterSeq}
	turns, next := pageProjectionTurns(s.turns, identityID, conversationID, after, limit)
	return turns, next, nil
}

func (s tracerProjectionSource) ListProjectionHeads(_ context.Context, identityID string) (map[string]int, error) {
	return projectionHeads(s.turns, identityID), nil
}

type reconciliationProjectionSource struct {
	mu    sync.Mutex
	turns []conversations.ProjectionTurn
	heads int
}

func (s *reconciliationProjectionSource) ListProjectionTurns(
	_ context.Context,
	identityID string,
	after conversations.ProjectionCursor,
	limit int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	return s.list(identityID, "", after, limit)
}

func (s *reconciliationProjectionSource) ListConversationProjectionTurns(
	_ context.Context,
	identityID, conversationID string,
	afterSeq, limit int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	return s.list(identityID, conversationID, conversations.ProjectionCursor{ConversationID: conversationID, Seq: afterSeq}, limit)
}

func (s *reconciliationProjectionSource) list(
	identityID, conversationID string,
	after conversations.ProjectionCursor,
	limit int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	turns, next := pageProjectionTurns(s.turns, identityID, conversationID, after, limit)
	return turns, next, nil
}

func (s *reconciliationProjectionSource) ListProjectionHeads(_ context.Context, identityID string) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heads++
	return projectionHeads(s.turns, identityID), nil
}

func (s *reconciliationProjectionSource) add(turn conversations.ProjectionTurn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.turns = append(s.turns, turn)
}

func (s *reconciliationProjectionSource) replaceContent(content string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := sha256.Sum256([]byte(content))
	s.turns[0].Content = content
	s.turns[0].ContentHash = hex.EncodeToString(sum[:])
}

// reconciliationProjectionSink keeps one record per (identity, conversation, seq), as the
// graph's unique index does, and counts an embedding only for content whose hash it does not
// already hold, as ApplyConversationProjection does.
type reconciliationProjectionSink struct {
	mu        sync.Mutex
	turns     map[string]arcadedb.ConversationTurnProjection
	embeds    map[string]int
	order     []int
	failApply int
}

func newReconciliationProjectionSink() *reconciliationProjectionSink {
	return &reconciliationProjectionSink{
		turns:  make(map[string]arcadedb.ConversationTurnProjection),
		embeds: make(map[string]int),
	}
}

func projectionSinkKey(identityID, conversationID string, seq int) string {
	return identityID + "/" + conversationID + "/" + strconv.Itoa(seq)
}

func (s *reconciliationProjectionSink) ApplyConversationProjection(_ context.Context, p arcadedb.ConversationProjection) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failApply > 0 {
		s.failApply--
		return context.DeadlineExceeded
	}
	for _, turn := range p.Turns {
		key := projectionSinkKey(turn.IdentityID, turn.ConversationID, turn.Seq)
		if s.turns[key].ContentHash != turn.ContentHash {
			s.embeds[key]++
		}
		s.turns[key] = turn
		s.order = append(s.order, turn.Seq)
	}
	return nil
}

func (s *reconciliationProjectionSink) turn(identityID, conversationID string, seq int) (arcadedb.ConversationTurnProjection, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	turn, ok := s.turns[projectionSinkKey(identityID, conversationID, seq)]
	return turn, ok
}

// ProjectedThroughSeq: this double keeps no watermark, so it claims nothing.
func (s *reconciliationProjectionSink) ProjectedThroughSeq(context.Context, string, string) (int, error) {
	return 0, nil
}

func (s *reconciliationProjectionSink) DeleteConversationProjection(_ context.Context, identityID, conversationID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, turn := range s.turns {
		if turn.IdentityID == identityID && turn.ConversationID == conversationID {
			delete(s.turns, key)
		}
	}
	return nil
}

func (s *reconciliationProjectionSink) DeleteIdentityConversationProjections(_ context.Context, identityID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, turn := range s.turns {
		if turn.IdentityID == identityID {
			delete(s.turns, key)
		}
	}
	return nil
}

func (s *reconciliationProjectionSink) PruneConversationProjections(_ context.Context, identityID string, live []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, turn := range s.turns {
		if turn.IdentityID == identityID && !slices.Contains(live, turn.ConversationID) {
			delete(s.turns, key)
		}
	}
	return nil
}

// postCommitProjectionSource records, for every offer's first page, how many turns were
// committed when the worker read it. An offer's replay ends on a read with no row, so the
// read after that one starts the next offer.
type postCommitProjectionSource struct {
	mu               sync.Mutex
	turns            []conversations.ProjectionTurn
	calls            int
	committedAtOffer []int
	replaying        map[string]bool
	err              error
	limits           []int
}

func (s *postCommitProjectionSource) record(ctx context.Context, p conversations.AppendTurnParams) {
	if (p.Role != llm.RoleUser && p.Role != llm.RoleAssistant) ||
		strings.TrimSpace(p.Content) == "" || len(p.ToolCalls) != 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := sha256.Sum256([]byte(p.Content))
	seq := len(s.turns) + 1
	s.turns = append(s.turns, conversations.ProjectionTurn{
		IdentityID: identityctx.IdentityID(ctx), ConversationID: p.ConversationID,
		Seq: seq, Role: string(p.Role), Content: p.Content,
		ContentHash: hex.EncodeToString(sum[:]),
		OccurredAt:  time.Date(2026, 8, 31, 12, 0, seq, 0, time.UTC),
		SourceRef:   "postgres://conversation/" + p.ConversationID + "/turn/" + strconv.Itoa(seq),
	})
}

func (s *postCommitProjectionSource) ListProjectionTurns(
	_ context.Context,
	identityID string,
	after conversations.ProjectionCursor,
	limit int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	return s.list(identityID, "", after, limit)
}

func (s *postCommitProjectionSource) ListConversationProjectionTurns(
	_ context.Context,
	identityID, conversationID string,
	afterSeq, limit int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	return s.list(identityID, conversationID, conversations.ProjectionCursor{ConversationID: conversationID, Seq: afterSeq}, limit)
}

func (s *postCommitProjectionSource) list(
	identityID, conversationID string,
	after conversations.ProjectionCursor,
	limit int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.limits = append(s.limits, limit)
	if s.replaying == nil {
		s.replaying = make(map[string]bool)
	}
	if conversationID != "" && !s.replaying[conversationID] {
		s.committedAtOffer = append(s.committedAtOffer, len(s.turns))
	}
	if s.err != nil {
		s.replaying[conversationID] = false
		return nil, after, s.err
	}
	turns, next := pageProjectionTurns(s.turns, identityID, conversationID, after, limit)
	s.replaying[conversationID] = next != after
	return turns, next, nil
}

func (s *postCommitProjectionSource) ListProjectionHeads(_ context.Context, identityID string) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return projectionHeads(s.turns, identityID), nil
}

func (s *postCommitProjectionSource) offers() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.committedAtOffer)
}

func (s *postCommitProjectionSource) replace(content string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := sha256.Sum256([]byte(content))
	s.turns[0].Content = content
	s.turns[0].ContentHash = hex.EncodeToString(sum[:])
}

func (s *postCommitProjectionSource) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.turns = nil
}

type postCommitConversationStore struct {
	*fakeConvStore
	source *postCommitProjectionSource
}

func (s *postCommitConversationStore) AppendTurn(ctx context.Context, p conversations.AppendTurnParams) error {
	if err := s.fakeConvStore.AppendTurn(ctx, p); err != nil {
		return err
	}
	s.source.record(ctx, p)
	return nil
}

func (s *postCommitConversationStore) AppendTurnSeq(ctx context.Context, p conversations.AppendTurnParams) (int, error) {
	seq, err := s.fakeConvStore.AppendTurnSeq(ctx, p)
	if err != nil {
		return 0, err
	}
	s.source.record(ctx, p)
	return seq, nil
}

func (s *postCommitConversationStore) AppendAssistantTurnWithCacheMetric(
	ctx context.Context,
	p conversations.AppendTurnParams,
	metric sqlc.InsertCacheMetricParams,
) error {
	if err := s.fakeConvStore.AppendAssistantTurnWithCacheMetric(ctx, p, metric); err != nil {
		return err
	}
	s.source.record(ctx, p)
	return nil
}
