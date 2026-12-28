package runner

import (
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/toolapprovals"
)

// A card that waits, and an approved call that has still to run, keep what stands behind them: the
// clear is refused and writes nothing.
func TestAClearWaitsForTheCards(t *testing.T) {
	for name, tc := range map[string]struct {
		arrange func(*openHarness)
		want    error
	}{
		"nothing waits":    {func(*openHarness) {}, nil},
		"a question":       {func(h *openHarness) { h.askCard(t, "ask", "Q") }, ErrCardWaiting},
		"a mail to review": {func(h *openHarness) { h.reviewCard(t, "review", "G", reviewDraftID) }, ErrCardWaiting},
		"a call to approve": {func(h *openHarness) {
			h.pendingCard(t, "card", "G")
			h.record("card", "G", toolapprovals.StatusPending, time.Time{})
		}, ErrCardWaiting},
		"an approved call that has to run": {func(h *openHarness) { h.record("card", "G", toolapprovals.StatusAccepted, time.Now()) }, ErrThreadBusy},
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			tc.arrange(h)
			turns, clears := h.turnCount(), 0
			seq, err := h.r.ClearConversation(WithThreadLockHeld(ownedCtx()), h.convID)
			if !errors.Is(err, tc.want) {
				t.Fatalf("clear = %v, want %v", err, tc.want)
			}
			if tc.want == nil {
				clears = 1
				if seq != turns {
					t.Errorf("the clear stands after turn %d, want %d", seq, turns)
				}
			}
			if h.conv.clears != clears || h.turnCount() != turns {
				t.Errorf("%d clears and %d turns, want %d and %d", h.conv.clears, h.turnCount(), clears, turns)
			}
		})
	}
}

func TestAClearNeedsTheLock(t *testing.T) {
	h := newOpenHarness(t)
	if _, err := h.r.ClearConversation(ownedCtx(), h.convID); err == nil || h.conv.clears != 0 {
		t.Fatalf("a clear without the lock = %v, %d clears", err, h.conv.clears)
	}
}
