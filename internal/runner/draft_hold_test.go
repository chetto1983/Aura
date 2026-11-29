package runner

import (
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/askuser"
)

// draftCard inserts a pending message-draft review pause, which has no tool_approvals record.
func (h *openHarness) draftCard(t *testing.T, token, callID string) askuser.Pending {
	t.Helper()
	if err := h.pause.Insert(ownedCtx(), askuser.InsertParams{
		Token: token, ConversationID: h.convID, Kind: "approval", ToolCallID: callID,
		ResumeContext: json.RawMessage(`{"type":"message_draft","draft_id":"d-1"}`),
	}); err != nil {
		t.Fatal(err)
	}
	pending, err := h.pause.GetByToken(ownedCtx(), token)
	if err != nil {
		t.Fatal(err)
	}
	return pending
}

// Measured 2026-11-29 (draft proof D2/D3): a wake ran a turn while only a draft card was open,
// so the history answered the draft's call with the crash stand-in and the send's own result
// landed after the wake's answer, dropped as an orphan. A pending draft holds the steers too.
func TestAPendingDraftHoldsTheSteersUntilItsReview(t *testing.T) {
	h := newOpenHarness(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.draftCard(t, "draft-token", "G")

	if held, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err != nil || !held || steers.holds != 1 {
		t.Fatalf("a pending draft: held %v, err %v, holds %d; want one hold", held, err, steers.holds)
	}
	h.r.releaseIfClosed(ownedCtx(), h.convID)
	if steers.releases != 0 {
		t.Fatalf("releases = %d while the draft waits, want none", steers.releases)
	}
	if err := h.pause.MarkResumed(ownedCtx(), "draft-token", askuser.ResumeAnswer{Action: askuser.ActionDecline}); err != nil {
		t.Fatal(err)
	}
	h.r.releaseIfClosed(ownedCtx(), h.convID)
	if steers.releases != 1 {
		t.Fatalf("releases = %d after the review, want one", steers.releases)
	}
}

// The review's own claim, its expiry included, gives the held steers their clock back.
func TestAResolvedDraftClaimReleasesTheSteers(t *testing.T) {
	h := newOpenHarness(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	pending := h.draftCard(t, "draft-token", "G")
	claim := h.r.resumeClaim(pending.Token, pending, ResponseInput{Action: askuser.ActionExpired, Content: expiredApprovalContent})
	if err := h.r.resumeCommitter.CommitResume(ownedCtx(), claim); err != nil {
		t.Fatal(err)
	}
	h.r.releaseAfterClaims(ownedCtx(), h.convID, claim)
	if steers.releases != 1 {
		t.Fatalf("releases = %d, want one", steers.releases)
	}
}

// A cancel resolves the draft pause in bulk, and the steers it held get their clock back.
func TestACancelOfADraftReleasesTheSteers(t *testing.T) {
	h := newOpenHarness(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.draftCard(t, "draft-token", "G")
	if err := h.r.cancelPauses(ownedCtx(), h.convID); err != nil {
		t.Fatal(err)
	}
	if steers.releases != 1 {
		t.Fatalf("releases = %d, want one", steers.releases)
	}
}
