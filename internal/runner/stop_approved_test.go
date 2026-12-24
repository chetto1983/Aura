package runner

import (
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/toolapprovals"
)

func TestStopApprovedNeedsTheConversationsLock(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	if err := h.r.StopApproved(ownedCtx(), h.convID); err == nil {
		t.Fatal("a stop without the lock was let through")
	}
	if got := h.records.status("rec-1"); got != toolapprovals.StatusAccepted {
		t.Fatalf("record = %s, want it untouched", got)
	}
}

func TestStopApprovedClosesTheAcceptedCallAlone(t *testing.T) {
	h, c := newClosingHarness(t)
	h.record("rec-1", "A", toolapprovals.StatusPending, time.Time{})
	h.record("rec-2", "G", toolapprovals.StatusAccepted, time.Now())
	h.record("rec-3", "R", toolapprovals.StatusRunning, time.Now())
	if err := h.r.StopApproved(WithThreadLockHeld(ownedCtx()), h.convID); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]toolapprovals.Status{
		"rec-1": toolapprovals.StatusPending, "rec-2": toolapprovals.StatusCancelled, "rec-3": toolapprovals.StatusRunning,
	} {
		if got := h.records.status(id); got != want {
			t.Fatalf("%s = %s, want %s", id, got, want)
		}
	}
	if last := h.lastTurn(); last.ToolCallID != "G" || len(c.claims) != 0 {
		t.Fatalf("last turn = %+v, claims = %+v; want G's answer alone", last, c.claims)
	}
}

func TestStopApprovedWithNoRecordStoreHasNothingToClose(t *testing.T) {
	h := newOpenHarness(t)
	h.r.toolApprovals = nil
	if err := h.r.StopApproved(WithThreadLockHeld(ownedCtx()), h.convID); err != nil {
		t.Fatal(err)
	}
}
