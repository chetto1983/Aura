package runner

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

func TestARunningCallKeepsTheTurnFromBeingReady(t *testing.T) {
	h := newOpenHarness(t, "A", "G", "H")
	h.record("rec-g", "G", toolapprovals.StatusAccepted, time.Now())
	h.record("rec-h", "H", toolapprovals.StatusRunning, time.Now())
	state, open, err := h.r.openParkedTurn(ownedCtx(), h.convID)
	if err != nil || !open || state.Ready() {
		t.Fatalf("one call accepted, one running: state %+v, open %v, err %v; want open and not ready", state, open, err)
	}
}

// Only the parked turn's own calls carry its decisions: a later answer to another turn's call on
// the same path does not restart the window.
func TestAnotherTurnsAnswerDoesNotMoveTheLastDecision(t *testing.T) {
	h := newOpenHarness(t)
	decided := time.Now().Add(-40 * time.Minute)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, decided)
	later, err := json.Marshal([]llm.ToolCall{agenttest.MakeToolCall("Z", "skill_manage", gatedDeleteArgs)})
	if err != nil {
		t.Fatal(err)
	}
	h.appendTurn(t, conversations.AppendTurnParams{Role: llm.RoleAssistant, ToolCalls: later})
	answer := h.appendTurn(t, conversations.AppendTurnParams{Role: llm.RoleTool, ToolCallID: "Z", Content: "deleted"})
	h.paths.written[answer] = decided.Add(20 * time.Minute)

	state, _, err := h.r.openParkedTurn(ownedCtx(), h.convID)
	if err != nil || !state.LastDecidedAt.Equal(decided) {
		t.Fatalf("LastDecidedAt = %v, %v; want the record's decision at %v", state.LastDecidedAt, err, decided)
	}
}

// D21: an accepted call waits thirty minutes from the turn's last decision for its continuation.
// The literal is the point: a bound read from the constant would move with it.
func TestAnAcceptedCallWaitsThirtyMinutes(t *testing.T) {
	decided := time.Now().Add(-time.Hour)

	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, decided)
	if n, err := h.r.settleStaleRecords(ownedCtx(), decided.Add(29*time.Minute+59*time.Second)); err != nil || n != 0 || h.records.status("rec-1") != toolapprovals.StatusAccepted {
		t.Fatalf("a second inside the window: closed %d, %v, record %s; want it accepted", n, err, h.records.status("rec-1"))
	}

	h = newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, decided)
	if n, err := h.r.settleStaleRecords(ownedCtx(), decided.Add(30*time.Minute+time.Second)); err != nil || n != 1 || h.records.status("rec-1") != toolapprovals.StatusNotRun {
		t.Fatalf("a second past the window: closed %d, %v, record %s; want it not_run", n, err, h.records.status("rec-1"))
	}
}

// offPathReader follows conversations.Store.PathAfter for turns that are not on the run's path:
// the anchor is read from its own path, and nothing follows it.
type offPathReader struct{ calls map[int][]string }

func (p offPathReader) PathAfter(_ context.Context, _ string, _, anchorSeq int) (conversations.PathTurn, []conversations.PathTurn, bool, error) {
	return conversations.PathTurn{Seq: anchorSeq, Role: llm.RoleAssistant, Calls: p.calls[anchorSeq]}, nil, false, nil
}

// With no open turn on the run's path, the first off-path turn answers with its own calls, so its
// cards still count.
func TestAnOffPathTurnAnswersWithItsOwnCalls(t *testing.T) {
	h := newOpenHarness(t)
	h.r.paths = offPathReader{calls: map[int][]string{9: {"G9"}, 11: {"G11"}}}
	for _, rec := range []toolapprovals.Record{
		{ID: "rec-9", Status: toolapprovals.StatusAccepted, ConversationID: h.convID, PauseToken: "rec-9", ToolCallID: "G9", AssistantSeq: 9, ToolName: "skill_manage"},
		{ID: "rec-11", Status: toolapprovals.StatusPending, ConversationID: h.convID, PauseToken: "rec-11", ToolCallID: "G11", AssistantSeq: 11, ToolName: "skill_manage"},
	} {
		h.records.add(rec)
	}
	h.pendingCard(t, "card-9", "G9")

	state, open, err := h.r.openParkedTurn(ownedCtx(), h.convID)
	if err != nil || !open || state.AssistantSeq != 9 || !slices.Equal(state.Calls, []string{"G9"}) || state.PendingCards != 1 {
		t.Fatalf("state %+v, open %v, err %v; want seq 9 with its call G9 and its one pending card", state, open, err)
	}
}
