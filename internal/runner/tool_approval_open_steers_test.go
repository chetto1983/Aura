package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// reviewDraftID is a message draft id as the store mints them; a review pause carrying it is one
// whose draft the store can look up.
const reviewDraftID = "0196f3a2-7c4e-7b1d-9a8e-3f2b1c0d4e5a"

// reviewCard inserts a pending message-draft review pause for callID whose draft id is draftID.
func (h *openHarness) reviewCard(t *testing.T, token, callID, draftID string) {
	t.Helper()
	if err := h.pause.Insert(ownedCtx(), askuser.InsertParams{
		Token: token, ConversationID: h.convID, Kind: "approval", ToolCallID: callID,
		ResumeContext: json.RawMessage(`{"type":"message_draft","draft_id":"` + draftID + `"}`),
	}); err != nil {
		t.Fatal(err)
	}
}

// askCard inserts a pending ask_user pause for callID, which no draft or record stands behind.
func (h *openHarness) askCard(t *testing.T, token, callID string) {
	t.Helper()
	if err := h.pause.Insert(ownedCtx(), askuser.InsertParams{
		Token: token, ConversationID: h.convID, Kind: "ask_user", ToolCallID: callID, Question: "Quale cartella?",
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAnAskUserCardAloneDoesNotHoldTheSteers(t *testing.T) {
	h := newOpenHarness(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.askCard(t, "ask-token", "Q")
	if held, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err != nil || held || steers.holds != 0 {
		t.Fatalf("an ask_user card: held %v, err %v, holds %d; want no hold", held, err, steers.holds)
	}
}

// The pending cards are read in token order, so a card before the review must not end the scan.
func TestACardBeforeAReviewDoesNotHideIt(t *testing.T) {
	h := newOpenHarness(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.askCard(t, "a-ask", "Q")
	h.reviewCard(t, "b-review", "G", reviewDraftID)
	if held, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err != nil || !held || steers.holds != 1 {
		t.Fatalf("an ask_user card before a review: held %v, err %v, holds %d; want one hold", held, err, steers.holds)
	}
}

// Without the draft store a runner cannot look a review's draft up, so the pause alone holds.
func TestWithoutADraftStoreAReviewHoldsTheSteers(t *testing.T) {
	h := newOpenHarness(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.reviewCard(t, "review-token", "G", reviewDraftID)
	if held, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err != nil || !held || steers.holds != 1 {
		t.Fatalf("no draft store: held %v, err %v, holds %d; want one hold", held, err, steers.holds)
	}
}

// Without the pause store there is no card to wait for, and nothing to answer.
func TestWithoutAPauseStoreNothingHoldsTheSteers(t *testing.T) {
	h := newOpenHarness(t)
	h.r.messageDrafts = unreachableDrafts(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.r.pause = nil
	if held, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err != nil || held || steers.holds != 0 {
		t.Fatalf("no pause store: held %v, err %v, holds %d; want no hold", held, err, steers.holds)
	}
}

// uncommittedRecords is the record store whose Open read its rows and then failed the commit after
// them, as toolapprovals.Store.Open returns both when db.WithIdentityTx's commit fails.
type uncommittedRecords struct{ *recordStore }

func (s uncommittedRecords) Open(ctx context.Context, owner, convID string) ([]toolapprovals.Record, error) {
	records, _ := s.recordStore.Open(ctx, owner, convID)
	return records, errRead
}

// A wake that cannot read whether it must wait reports the failure and holds nothing: the steer
// path delivers nothing on an error either.
func TestAnUnreadableConversationFailsTheHold(t *testing.T) {
	for name, wire := range map[string]func(h *openHarness){
		"cards": func(h *openHarness) { h.r.pause = failingPending{h.pause} },
		"records": func(h *openHarness) {
			h.r.toolApprovals = failingRecords{recordStore: h.records, openErr: errRead}
		},
		"records read, commit failed": func(h *openHarness) {
			h.record("rec-1", "G", toolapprovals.StatusPending, time.Time{})
			h.r.toolApprovals = uncommittedRecords{h.records}
		},
		"parked turn's path": func(h *openHarness) {
			h.record("rec-1", "G", toolapprovals.StatusPending, time.Time{})
			h.r.paths = failingPaths{}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			steers := &countingSteers{}
			h.r.steerHold = steers
			wire(h)
			if _, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); !errors.Is(err, errRead) || steers.holds != 0 {
				t.Fatalf("err %v, holds %d; want the read's error and no hold", err, steers.holds)
			}
		})
	}
}

// A close whose records cannot be read leaves the steers held and says so in the log.
func TestReleaseIfClosedKeepsTheSteersWhenTheRecordsAreUnreadable(t *testing.T) {
	logs := captureLogs(t)
	h := newOpenHarness(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.r.toolApprovals = failingRecords{recordStore: h.records, openErr: errRead}
	h.r.releaseIfClosed(ownedCtx(), h.convID)
	if steers.releases != 0 {
		t.Fatalf("unreadable records: %d releases, want none", steers.releases)
	}
	if got := logs.String(); !strings.Contains(got, "the steers behind a closed parked turn stay held") || !strings.Contains(got, errRead.Error()) {
		t.Fatalf("log = %q, want the held-steers warning with the read's error", got)
	}
}
