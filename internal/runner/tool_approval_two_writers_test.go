package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// secondRunner is another process over the harness's stores: the same records, turns and
// committer, with thread locks of its own.
func secondRunner(t *testing.T, h *openHarness) *Runner {
	t.Helper()
	r, _, _ := newTestRunner(t, agenttest.NewFakeClient())
	r.Conv, r.pause, r.resumeCommitter, r.toolApprovals, r.paths = h.r.Conv, h.r.pause, h.r.resumeCommitter, h.records, h.paths
	return r
}

func (h *openHarness) answersFor(callID string) []string {
	h.conv.mu.Lock()
	defer h.conv.mu.Unlock()
	var out []string
	for _, turn := range h.conv.turns[h.convID] {
		if turn.Role == llm.RoleTool && turn.ToolCallID == callID {
			out = append(out, turn.Content)
		}
	}
	return out
}

func TestACallAnotherProcessRecoveredKeepsOneAnswer(t *testing.T) {
	logs := captureLogs(t)
	h := newOpenHarness(t)
	h.record("G", "G", toolapprovals.StatusAccepted, time.Now())
	other := secondRunner(t, h)
	h.r.registry.Register(&parkFixtureTool{spec: parkFixtureSpec("skill_manage", true), onRun: func() {
		if n, err := other.settleStaleRecords(ownedCtx(), time.Now()); err != nil || n != 1 {
			t.Errorf("the other process settled %d, %v; want the running call", n, err)
		}
	}})
	if _, err := drain(h.r.Turn(ownedCtx(), h.convID, nil)); err != nil {
		t.Errorf("turn: %v", err)
	}
	answers := h.answersFor("G")
	if len(answers) != 1 || answers[0] != unknownText("skill_manage", gatedBrief) {
		t.Fatalf("answers for G = %q, want only the unknown one", answers)
	}
	if got := h.records.status("G"); got != toolapprovals.StatusUnknown {
		t.Fatalf("record = %s, want unknown", got)
	}
	if calls := len(h.client.Requests); calls != 1 {
		t.Fatalf("model calls = %d, want the turn to go on", calls)
	}
	if out := logs.String(); !strings.Contains(out, "its result was not stored") {
		t.Fatalf("log = %q, want the dropped result", out)
	}
}

// resultAfterTheLiveSide is a record store whose result read lands before the live side stores
// the result: it answers "no result", then the recovery moves on a stale reading.
type resultAfterTheLiveSide struct {
	*recordStore
	live func()
}

func (s resultAfterTheLiveSide) ResultCommitted(context.Context, string, toolapprovals.Record) (bool, error) {
	s.live()
	return false, nil
}

func TestARecoveryThatReadBeforeTheResultLandedAppendsNothing(t *testing.T) {
	h := newOpenHarness(t)
	h.record("G", "G", toolapprovals.StatusRunning, time.Now())
	other := secondRunner(t, h)
	tr := &turnTracker{convID: h.convID, persistedCalls: map[string]persistedCall{"G": {recordID: "G", started: true}}}
	other.toolApprovals = resultAfterTheLiveSide{recordStore: h.records, live: func() {
		if err := h.r.persistToolTurnEvent(ownedCtx(), tr, &agent.ToolInvocation{
			Event: agent.ToolInvocationEnd, ToolCallID: "G", ToolName: "skill_manage",
			ResultPreview: "ran skill_manage", HistoryContent: "ran skill_manage",
		}); err != nil {
			t.Errorf("live persist: %v", err)
		}
	}}
	if n, err := other.settleStaleRecords(ownedCtx(), time.Now()); err != nil || n != 0 {
		t.Fatalf("settled %d, %v; want nothing left to settle", n, err)
	}
	if answers := h.answersFor("G"); len(answers) != 1 || answers[0] != "ran skill_manage" {
		t.Fatalf("answers for G = %q, want only the real result", answers)
	}
	if got := h.records.status("G"); got != toolapprovals.StatusDone {
		t.Fatalf("record = %s, want done", got)
	}
}
