package runner

import (
	"context"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// An accepted call whose run was stopped before it started is answered held: its record ends
// not_run, never done, and its call keeps the run-stopped answer.
func TestAnApprovedCallStoppedBeforeItStartsIsNotRun(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	tr := &turnTracker{convID: h.convID, persistedCalls: map[string]persistedCall{"G": {recordID: "rec-1"}}}
	ctx, stop := context.WithCancel(ownedCtx())
	stop()
	for _, ti := range []*agent.ToolInvocation{
		{Event: agent.ToolInvocationStart, ToolCallID: "G", ToolName: "skill_manage"},
		{Event: agent.ToolInvocationEnd, ToolCallID: "G", ToolName: "skill_manage", Status: "ok", Held: true,
			ResultPreview: tools.ErrRunStopped.Error(), HistoryContent: tools.ErrRunStopped.Error()},
	} {
		if err := h.r.persistEvent(ctx, tr, &agent.Event{Actions: agent.Actions{ToolInvocation: ti}}); err != nil {
			t.Fatalf("persist %s: %v", ti.Event, err)
		}
	}
	if got := h.records.status("rec-1"); got != toolapprovals.StatusNotRun {
		t.Fatalf("record = %s, want not_run", got)
	}
	if last := h.lastTurn(); last.ToolCallID != "G" || !last.Held || last.Content != tools.ErrRunStopped.Error() {
		t.Fatalf("last turn = %+v, want G's held run-stopped answer", last)
	}
}
