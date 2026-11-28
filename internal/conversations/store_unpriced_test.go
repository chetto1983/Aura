//go:build db_integration

package conversations

import (
	"testing"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/llm"
)

// An assistant turn with no honest price adds nothing to total_cost_usd and is counted in
// unpriced_turns instead (migration 0162); a priced turn and a user turn count nothing.
func TestAppendTurnCountsTheUnpricedTurnTheTotalLeavesOut(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	convID := newConversation(t, s)
	ctx := ownerCtx()
	for _, d := range []AppendTurnParams{
		{ConversationID: convID, Seq: 1, Role: llm.RoleUser, Content: "a", InputTokens: 10},
		{ConversationID: convID, Seq: 2, Role: llm.RoleAssistant, Content: "b", InputTokens: 10, CostUSD: 0.25},
		{ConversationID: convID, Seq: 3, Role: llm.RoleUser, Content: "c", InputTokens: 10},
		{ConversationID: convID, Seq: 4, Role: llm.RoleAssistant, Content: "d", InputTokens: 10, CostUnknown: true},
	} {
		if err := s.AppendTurn(ctx, d); err != nil {
			t.Fatalf("AppendTurn seq %d: %v", d.Seq, err)
		}
	}
	for name, get := range map[string]func() (Conversation, error){
		"Get":             func() (Conversation, error) { return s.Get(ctx, convID) },
		"GetForIdentity":  func() (Conversation, error) { return s.GetForIdentity(ctx, convID, localID) },
		"ListForIdentity": func() (Conversation, error) { return listed(t, s, convID) },
	} {
		c, err := get()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.UnpricedTurns != 1 || c.TotalCostUSD != 0.25 || c.TotalInputTokens != 40 {
			t.Fatalf("%s = cost %v, unpriced %d, input %d; want 0.25, 1, 40", name, c.TotalCostUSD, c.UnpricedTurns, c.TotalInputTokens)
		}
	}
}

// The runner's own write, AppendAssistantTurnWithCacheMetric with an allocated seq, counts
// the unpriced turn on the conversation in the same transaction that leaves its metric NULL.
func TestAppendAssistantTurnWithCacheMetricCountsAnUnpricedTurn(t *testing.T) {
	pool := migratedPool(t)
	s := newStore(t, pool)
	convID := newConversation(t, s)
	ctx := ownerCtx()
	id, err := db.ParseUUID("conversation_id", convID)
	if err != nil {
		t.Fatalf("parse conv id: %v", err)
	}
	if err := s.AppendAssistantTurnWithCacheMetric(ctx, AppendTurnParams{
		ConversationID: convID, Role: llm.RoleAssistant, Content: "done", InputTokens: 7, CostUnknown: true,
	}, sqlc.InsertCacheMetricParams{ConversationID: id, PromptTokens: 7}); err != nil {
		t.Fatalf("AppendAssistantTurnWithCacheMetric: %v", err)
	}
	c, err := s.Get(ctx, convID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if c.UnpricedTurns != 1 || c.TotalCostUSD != 0 {
		t.Fatalf("conversation = cost %v, unpriced %d; want 0 and 1", c.TotalCostUSD, c.UnpricedTurns)
	}
}

func listed(t *testing.T, s *Store, convID string) (Conversation, error) {
	t.Helper()
	all, err := s.ListForIdentity(ownerCtx(), localID, false)
	for _, c := range all {
		if c.ID == convID {
			return c, err
		}
	}
	t.Fatalf("ListForIdentity did not list %s (%v)", convID, err)
	return Conversation{}, err
}
