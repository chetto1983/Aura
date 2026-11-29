package runner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

var errRead = errors.New("read failed")

// failingRecords is the record store whose Open or Decided read fails.
type failingRecords struct {
	*recordStore
	openErr, decidedErr error
}

func (s failingRecords) Open(ctx context.Context, owner, convID string) ([]toolapprovals.Record, error) {
	if s.openErr != nil {
		return nil, s.openErr
	}
	return s.recordStore.Open(ctx, owner, convID)
}

func (s failingRecords) Decided(ctx context.Context, owner, convID string, seq int) ([]toolapprovals.Record, error) {
	if s.decidedErr != nil {
		return nil, s.decidedErr
	}
	return s.recordStore.Decided(ctx, owner, convID, seq)
}

// failingPending is the pause store whose list of pending cards fails.
type failingPending struct{ *fakePauseStore }

func (failingPending) ListPending(context.Context, string) ([]askuser.Pending, error) {
	return nil, errRead
}

// failingPaths is a path reader that cannot read the conversation.
type failingPaths struct{}

func (failingPaths) PathAfter(context.Context, string, int, int) (conversations.PathTurn, []conversations.PathTurn, bool, error) {
	return conversations.PathTurn{}, nil, false, errRead
}

// countingSteers counts the holds and releases of the queued steers.
type countingSteers struct {
	holds, releases int
	holdErr         error
}

func (s *countingSteers) Hold(context.Context, string) error {
	s.holds++
	return s.holdErr
}

func (s *countingSteers) Release(context.Context, string) error {
	s.releases++
	return nil
}

// A read that fails once a record is known to be open still reports the turn open: no caller may
// take a failed read for a conversation with nothing parked and write after the parked turn.
func TestAFailedReadOfAnOpenParkedTurnStillReportsItOpen(t *testing.T) {
	for name, wire := range map[string]func(h *openHarness){
		"no path reader": func(h *openHarness) { h.r.paths = nil },
		"path":           func(h *openHarness) { h.r.paths = failingPaths{} },
		"records":        func(h *openHarness) { h.r.toolApprovals = failingRecords{recordStore: h.records, decidedErr: errRead} },
		"cards":          func(h *openHarness) { h.r.pause = failingPending{h.pause} },
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
			wire(h)
			if _, open, err := h.r.openParkedTurn(ownedCtx(), h.convID); err == nil || !open {
				t.Fatalf("openParkedTurn = open %v, err %v; want open with the read's error", open, err)
			}
		})
	}
}

// Before any record is read, a failure says nothing about the turn: closed, with the error.
func TestAFailedReadBeforeAnyRecordReportsTheError(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	h.r.toolApprovals = failingRecords{recordStore: h.records, openErr: errRead}
	if _, open, err := h.r.openParkedTurn(ownedCtx(), h.convID); !errors.Is(err, errRead) || open {
		t.Fatalf("records unreadable: open %v, err %v; want closed with the read's error", open, err)
	}
	if _, open, err := h.r.openParkedTurn(context.Background(), "no-such-conversation"); err == nil || open {
		t.Fatalf("unknown conversation: open %v, err %v; want closed with an error", open, err)
	}
}

// Records of a turn off the run's path answer only when no open turn is on it, and then the first.
func TestTheParkedTurnOnThePathWinsOverOneOffIt(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	off := toolapprovals.Record{ID: "rec-off", Status: toolapprovals.StatusAccepted, ConversationID: h.convID,
		PauseToken: "rec-off", ToolCallID: "G", AssistantSeq: 9, ToolName: "skill_manage"}

	h.records.records = append([]toolapprovals.Record{off}, h.records.records...)
	state, open, err := h.r.openParkedTurn(ownedCtx(), h.convID)
	if err != nil || !open || state.AssistantSeq != openParkedSeq {
		t.Fatalf("off-path turn first: seq %d, open %v, err %v; want the on-path turn %d", state.AssistantSeq, open, err, openParkedSeq)
	}

	h.records.records = []toolapprovals.Record{off}
	state, open, err = h.r.openParkedTurn(ownedCtx(), h.convID)
	if err != nil || !open || state.AssistantSeq != off.AssistantSeq || len(state.Records) != 1 {
		t.Fatalf("only an off-path turn: state %+v, open %v, err %v; want that turn, open", state, open, err)
	}
}

func TestHoldBehindParkedTurnHoldsOnlyWhileItIsOpen(t *testing.T) {
	h := newOpenHarness(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	if held, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err != nil || held || steers.holds != 0 {
		t.Fatalf("nothing parked: held %v, err %v, holds %d; want no hold", held, err, steers.holds)
	}

	h.record("rec-1", "G", toolapprovals.StatusPending, time.Time{})
	if held, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err != nil || !held || steers.holds != 1 {
		t.Fatalf("parked: held %v, err %v, holds %d; want one hold", held, err, steers.holds)
	}

	steers.holdErr = errRead
	if held, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); !errors.Is(err, errRead) || !held {
		t.Fatalf("hold fails: held %v, err %v; want held with the hold's error", held, err)
	}

	h.r.steerHold = nil
	if held, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err != nil || !held {
		t.Fatalf("no steer holder: held %v, err %v; want held and no error", held, err)
	}
}

func TestReleaseIfClosedReleasesOnlyAClosedTurn(t *testing.T) {
	h := newOpenHarness(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.record("rec-1", "G", toolapprovals.StatusPending, time.Time{})
	h.r.releaseIfClosed(ownedCtx(), h.convID)
	if steers.releases != 0 {
		t.Fatalf("open turn: %d releases, want none", steers.releases)
	}

	h.r.paths = failingPaths{}
	h.r.releaseIfClosed(ownedCtx(), h.convID)
	if steers.releases != 0 {
		t.Fatalf("unreadable turn: %d releases, want none", steers.releases)
	}

	h.r.paths = h.paths
	if err := h.records.Transition(ownedCtx(), "", "rec-1", toolapprovals.StatusPending, toolapprovals.StatusDeclined); err != nil {
		t.Fatal(err)
	}
	h.r.releaseIfClosed(ownedCtx(), h.convID)
	if steers.releases != 1 {
		t.Fatalf("closed turn: %d releases, want one", steers.releases)
	}
}
