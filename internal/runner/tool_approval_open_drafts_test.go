package runner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// unreachableDrafts is the draft store over a database that refuses every connection. pgxpool.New
// is lazy, so the store's own guards (an id that is not a draft's) still answer, and any read that
// reaches the wire fails at once on port 1.
func unreachableDrafts(t *testing.T) *messagedrafts.Store {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), "postgres://u:p@127.0.0.1:1/nowhere?sslmode=disable&connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return messagedrafts.NewStore(pool)
}

// A review whose draft the store does not know sends nothing: it neither holds the steers nor
// fails the wake, and its answer is the store's, not this runner's. draftCard's id is not a draft's.
func TestAReviewWhoseDraftIsGoneHoldsNothing(t *testing.T) {
	h := newOpenHarness(t)
	h.r.messageDrafts = unreachableDrafts(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.draftCard(t, "draft-token", "G")
	if held, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err != nil || held || steers.holds != 0 {
		t.Fatalf("a review without its draft: held %v, err %v, holds %d; want no hold", held, err, steers.holds)
	}
	h.r.releaseIfClosed(ownedCtx(), h.convID)
	if steers.releases != 1 {
		t.Fatalf("releases = %d, want one", steers.releases)
	}
}

// A draft store that cannot be read fails both reads of a review: whether its draft expired, and
// whether it still holds the conversation. Neither may pass for "nothing to wait for".
func TestADraftStoreThatCannotBeReadFailsTheWake(t *testing.T) {
	h := newOpenHarness(t)
	h.r.messageDrafts = unreachableDrafts(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.reviewCard(t, "review-token", "G", reviewDraftID)

	if err := h.r.answerExpiredDrafts(ownedCtx(), h.convID); err == nil {
		t.Fatal("answerExpiredDrafts = nil, want the store's error")
	}
	if held, err := h.r.steersMustWait(ownedCtx(), h.convID); err == nil || !held {
		t.Fatalf("steersMustWait = held %v, err %v; want held with the store's error", held, err)
	}
	if _, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err == nil || steers.holds != 0 {
		t.Fatalf("holdBehindParkedTurn: err %v, holds %d; want the store's error and no hold", err, steers.holds)
	}
}

// A card before the review in token order, an ask_user card or a review whose draft is gone, must
// not end the scan for expired drafts.
func TestAnExpiredDraftScanReadsPastACard(t *testing.T) {
	for name, before := range map[string]func(t *testing.T, h *openHarness){
		"ask_user":   func(t *testing.T, h *openHarness) { h.askCard(t, "a-ask", "Q") },
		"gone draft": func(t *testing.T, h *openHarness) { h.draftCard(t, "a-gone", "D-gone") },
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			h.r.messageDrafts = unreachableDrafts(t)
			before(t, h)
			h.reviewCard(t, "b-review", "G", reviewDraftID)
			if err := h.r.answerExpiredDrafts(ownedCtx(), h.convID); err == nil {
				t.Fatal("answerExpiredDrafts = nil, want the review's draft read and the store's error")
			}
		})
	}
}

// The parked turn's own review is read before the wake waits behind the turn: a store that is down
// fails the wake instead of holding it as if the review were known to be live.
func TestAParkedTurnsReviewOnADownStoreFailsTheWake(t *testing.T) {
	h := newOpenHarness(t, "A", "G", "D")
	h.r.messageDrafts = unreachableDrafts(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	h.reviewCard(t, "review-token", "D", reviewDraftID)
	if _, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err == nil || steers.holds != 0 {
		t.Fatalf("holdBehindParkedTurn: err %v, holds %d; want the store's error and no hold", err, steers.holds)
	}
}

// While a turn is parked only its own drafts are answered: an older draft's answer would land
// after the parked turn. The older draft is not even read, so the store being down cannot fail
// the wake, which waits behind the parked turn.
func TestAnOlderDraftIsLeftAloneWhileATurnIsParked(t *testing.T) {
	h := newOpenHarness(t)
	h.r.messageDrafts = unreachableDrafts(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.record("rec-1", "G", toolapprovals.StatusPending, time.Time{})
	h.reviewCard(t, "older-review", "D-older", reviewDraftID)
	if held, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); err != nil || !held || steers.holds != 1 {
		t.Fatalf("an older review behind a parked turn: held %v, err %v, holds %d; want one hold", held, err, steers.holds)
	}
}

// When the records cannot be read, no draft is answered: which drafts belong to a parked turn is
// unknown, and answering an older one could strand it.
func TestUnreadableRecordsAnswerNoDraft(t *testing.T) {
	h := newOpenHarness(t)
	h.r.messageDrafts = unreachableDrafts(t)
	h.r.toolApprovals = failingRecords{recordStore: h.records, openErr: errRead}
	h.reviewCard(t, "review-token", "G", reviewDraftID)
	if err := h.r.answerExpiredDrafts(ownedCtx(), h.convID); !errors.Is(err, errRead) {
		t.Fatalf("answerExpiredDrafts = %v, want the records' read error before any draft is read", err)
	}
}

func TestUnreadableCardsFailTheExpiredDraftScan(t *testing.T) {
	h := newOpenHarness(t)
	h.r.messageDrafts = unreachableDrafts(t)
	h.r.pause = failingPending{h.pause}
	if err := h.r.answerExpiredDrafts(ownedCtx(), h.convID); !errors.Is(err, errRead) {
		t.Fatalf("answerExpiredDrafts = %v, want the cards' read error", err)
	}
}
