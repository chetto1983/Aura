//go:build db_integration

// Stop on a conversation that goes on from an approval, on the real Runner and stores:
//
//	go test -tags db_integration -race ./internal/agui -run 'TestStopOver' -count=1
package agui

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

func (h *parkedHTTP) stop() {
	h.t.Helper()
	if code, body := h.post("/api/conversations/"+h.convID+"/stop", ""); code != http.StatusAccepted {
		h.t.Fatalf("stop = %d %s, want 202", code, body)
	}
}

func (h *parkedHTTP) accept(cards map[string]string, ids ...string) {
	h.t.Helper()
	for _, id := range ids {
		if code, body := h.resolve(cards[id], askuser.ActionAccept); code != http.StatusOK {
			h.t.Fatalf("resolve %s = %d %s", id, code, body)
		}
	}
}

func (h *parkedHTTP) wantStatuses(seq int, want map[string]toolapprovals.Status) {
	h.t.Helper()
	got := h.statuses(seq)
	for id, status := range want {
		if got[id] != status {
			h.t.Fatalf("records = %v, want %v", got, want)
		}
	}
}

func TestStopOverTwoApprovedCallsRunsNeither(t *testing.T) {
	h, cards, seq := parkedTwo(t, answerWith("F", "Nothing was deleted."))
	h.accept(cards, "G1", "G2")
	h.stop()
	h.stop()
	h.settled()
	if code, body := h.post("/agent/run", h.continueRun()); code != http.StatusNoContent {
		t.Fatalf("the page's late run = %d %s, want nothing to do", code, body)
	}
	h.wantStatuses(seq, map[string]toolapprovals.Status{"G1": toolapprovals.StatusCancelled, "G2": toolapprovals.StatusCancelled})
	h.wantModelCalls(1)

	h.run(h.userRun("what happened?"))
	if len(h.skill.runs()) != 0 {
		t.Fatalf("runs = %v, want none", h.skill.runs())
	}
	reqs := h.client.RecordedRequests()
	for _, id := range []string{"G1", "G2"} {
		if got := toolMessages(reqs[len(reqs)-1], id); len(got) != 1 || !strings.Contains(got[0], "was cancelled before") {
			t.Fatalf("the model read %s as %q, want one cancelled answer", id, got)
		}
	}
}

func TestStopOverOneApprovedCallLeavesTheOtherCard(t *testing.T) {
	h, cards, seq := parkedTwo(t, answerWith("F", "The second is gone."), answerWith("F2", "Too much."))
	h.accept(cards, "G1")
	h.stop()
	h.wantStatuses(seq, map[string]toolapprovals.Status{"G1": toolapprovals.StatusCancelled, "G2": toolapprovals.StatusPending})
	if left := h.cards(); len(left) != 1 || left["G2"] != cards["G2"] {
		t.Fatalf("cards = %v, want the second alone", left)
	}
	h.decide(cards["G2"], askuser.ActionAccept, "continued")
	h.settled()
	h.wantStatuses(seq, map[string]toolapprovals.Status{"G1": toolapprovals.StatusCancelled, "G2": toolapprovals.StatusDone})
	if !h.skill.ranOnly(deleteSecond) {
		t.Fatalf("runs = %v, want the second alone", h.skill.runs())
	}
	h.wantModelCalls(2)
}

// The first call has begun, so its line does not say cancelled; the second never runs.
func TestStopOverACallThatHasBegun(t *testing.T) {
	skill := &parkedSkill{hold: true, started: make(chan struct{})}
	h, cards, seq := parkedTwoWith(t, skill, answerWith("F", "Too much."))
	h.accept(cards, "G1", "G2")
	resp := h.send("/agent/run", h.continueRun())
	defer resp.Body.Close()
	select {
	case <-skill.started:
	case <-time.After(30 * time.Second):
		t.Fatal("the approved call never started")
	}
	h.stop()
	h.settled()
	got := h.statuses(seq)
	if got["G1"] == toolapprovals.StatusCancelled || slices.Contains([]toolapprovals.Status{toolapprovals.StatusAccepted, toolapprovals.StatusDone, toolapprovals.StatusRunning}, got["G2"]) {
		t.Fatalf("records = %v; want G1 never cancelled and G2 closed without running", got)
	}
	if !skill.ranOnly(deleteFirst) {
		t.Fatalf("runs = %v, want the first alone", skill.runs())
	}
}
