package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// A close that finds its pending record already decided by another writer, the lock-free 48 h
// sweep or an accept in another process, does not fail the message that asked for it: a record
// left expired keeps its winner's answer, and one left accepted is closed as an accepted one.
func TestAPendingCloseThatLosesItsClaimLeavesTheWinnersAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		winner      toolapprovals.Status
		want        toolapprovals.Status
		wantAnswers int
	}{
		"the sweep expired it":          {winner: toolapprovals.StatusExpired, want: toolapprovals.StatusExpired},
		"another process accepted it":   {winner: toolapprovals.StatusAccepted, want: toolapprovals.StatusNotRun, wantAnswers: 1},
		"another process declined it":   {winner: toolapprovals.StatusDeclined, want: toolapprovals.StatusDeclined},
		"another process cancelled it":  {winner: toolapprovals.StatusCancelled, want: toolapprovals.StatusCancelled},
		"another message closed it too": {winner: toolapprovals.StatusNotRun, want: toolapprovals.StatusNotRun},
	} {
		t.Run(name, func(t *testing.T) {
			h, c := newClosingHarness(t)
			h.record("rec-1", "G", toolapprovals.StatusPending, time.Time{})
			h.pendingCard(t, "rec-1", "G")
			stale := h.records.list(func(toolapprovals.Record) bool { return true })
			if err := h.records.Transition(ownedCtx(), "", "rec-1", toolapprovals.StatusPending, tc.winner); err != nil {
				t.Fatal(err)
			}
			if err := h.pause.MarkResumed(ownedCtx(), "rec-1", askuser.ResumeAnswer{Action: askuser.ActionExpired}); err != nil {
				t.Fatal(err)
			}
			before := h.turnCount()
			if err := h.r.closeParkedTurn(ownedCtx(), h.convID, stale, toolapprovals.StatusNotRun); err != nil {
				t.Fatalf("a lost claim failed the close: %v", err)
			}
			if got := h.records.status("rec-1"); got != tc.want {
				t.Fatalf("record = %s, want %s", got, tc.want)
			}
			if got := h.turnCount() - before; got != tc.wantAnswers {
				t.Fatalf("answers appended = %d, want %d", got, tc.wantAnswers)
			}
			if tc.wantAnswers == 1 && h.lastTurn().Content != notRunText(t) {
				t.Fatalf("last turn = %+v, want the not_run text", h.lastTurn())
			}
			if len(c.claims) != 0 {
				t.Fatalf("claims committed = %+v, want none", c.claims)
			}
		})
	}
}

// A3: a message from a tab whose leaf is the parked turn itself settles on the path written last,
// where the running call's committed result sits after the parked turn: the call is done, and no
// unknown answer is appended next to its real result.
func TestAMessageOnTheParkedTurnKeepsAResultOnTheHead(t *testing.T) {
	msg := "something else"
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusRunning, time.Now())
	h.r.toolApprovals = committedRecords{recordStore: h.records, committed: true}
	h.appendTurn(t, conversations.AppendTurnParams{Role: llm.RoleTool, ToolCallID: "G", Content: "deleted"})
	before := h.turnCount()
	if _, _, err := h.r.prepareParkedTurn(WithBranchLeaf(ownedCtx(), openParkedSeq), h.convID, turnInput{visibleUserMsg: &msg}); err != nil {
		t.Fatal(err)
	}
	if got := h.records.status("rec-1"); got != toolapprovals.StatusDone {
		t.Fatalf("record = %s, want done: its result is on the head", got)
	}
	if h.turnCount() != before {
		t.Fatalf("turns %d -> %d: an answer was appended next to the call's real result", before, h.turnCount())
	}
}

// racingRecords is a record store on which another process settles the running record between the
// recovery's result read and its move.
type racingRecords struct {
	*recordStore
	settleTo toolapprovals.Status
}

func (s racingRecords) ResultCommitted(ctx context.Context, _ string, rec toolapprovals.Record) (bool, error) {
	if err := s.Transition(ctx, "", rec.ID, toolapprovals.StatusRunning, s.settleTo); err != nil {
		return false, err
	}
	return false, nil
}

// A recovery that loses its move to another process leaves the record to that process: the turn
// or the wake that ran it goes on, and the call gets no second answer.
func TestARecoveryThatLosesItsMoveLeavesTheRecordToItsWinner(t *testing.T) {
	for _, winner := range []toolapprovals.Status{toolapprovals.StatusDone, toolapprovals.StatusUnknown} {
		t.Run(string(winner), func(t *testing.T) {
			h := newOpenHarness(t)
			h.record("rec-1", "G", toolapprovals.StatusRunning, time.Now())
			h.r.toolApprovals = racingRecords{recordStore: h.records, settleTo: winner}
			before := h.turnCount()
			if _, _, err := h.r.settleParkedTurn(ownedCtx(), h.convID, 0, time.Now()); err != nil {
				t.Fatalf("a lost recovery failed the settle: %v", err)
			}
			if got := h.records.status("rec-1"); got != winner {
				t.Fatalf("record = %s, want the winner's %s", got, winner)
			}
			if h.turnCount() != before {
				t.Fatalf("turns %d -> %d: the loser answered the call", before, h.turnCount())
			}
		})
	}
}

// lostPauseClaims is a committer whose every pending claim finds its pause already resumed and,
// as the pool committer's transaction does, rolls its decision back with it.
type lostPauseClaims struct{ *closingCommitter }

func (lostPauseClaims) CommitResume(context.Context, ResumeClaim) error {
	return askuser.ErrPauseNotFound
}

// A record whose pause claim was lost and that still reads pending has no winner: its card is
// still open, so the close fails instead of letting the message go on beside it.
func TestALostClaimOnAStillPendingRecordFailsTheClose(t *testing.T) {
	h, c := newClosingHarness(t)
	h.r.resumeCommitter = lostPauseClaims{c}
	h.record("rec-1", "G", toolapprovals.StatusPending, time.Time{})
	h.pendingCard(t, "rec-1", "G")
	stale := h.records.list(func(toolapprovals.Record) bool { return true })
	before := h.turnCount()
	err := h.r.closeParkedTurn(ownedCtx(), h.convID, stale, toolapprovals.StatusNotRun)
	if err == nil || !strings.Contains(err.Error(), "G") {
		t.Fatalf("close = %v, want an error naming the call", err)
	}
	if got := h.records.status("rec-1"); got != toolapprovals.StatusPending {
		t.Fatalf("record = %s, want it left pending", got)
	}
	if h.turnCount() != before {
		t.Fatalf("turns %d -> %d: the call was answered", before, h.turnCount())
	}
}
