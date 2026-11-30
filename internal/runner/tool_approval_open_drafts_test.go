package runner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// errDraftStoreDown is what every read of unreachableDrafts' store fails with.
var errDraftStoreDown = errors.New("draft store down")

// unreachableDrafts is the draft store over a pool that refuses every connection before dialing:
// pgxpool.NewWithConfig is lazy and BeforeConnect fails, so the store's own guards (an id that is
// not a draft's) still answer, and any read that reaches the pool fails with errDraftStoreDown.
func unreachableDrafts(t *testing.T) *messagedrafts.Store {
	t.Helper()
	cfg, err := pgxpool.ParseConfig("postgres://u:p@127.0.0.1:1/nowhere?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	cfg.BeforeConnect = func(context.Context, *pgx.ConnConfig) error { return errDraftStoreDown }
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return messagedrafts.NewStore(pool)
}

// wantDraftAnswerFailure fails t unless err is the store's failure to read reviewDraftID's draft
// while answering the settled reviews.
func wantDraftAnswerFailure(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, errDraftStoreDown) || !strings.Contains(err.Error(), "answer the settled draft "+reviewDraftID) {
		t.Fatalf("err = %v, want the store's failure answering the expired draft %s", err, reviewDraftID)
	}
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

// With nothing parked, a review on a store that is down cannot be read for whether it still holds
// the conversation: a close keeps the steers held and says why, and a wake fails.
func TestADraftStoreThatCannotBeReadKeepsTheSteersHeld(t *testing.T) {
	logs := captureLogs(t)
	h := newOpenHarness(t)
	h.r.messageDrafts = unreachableDrafts(t)
	steers := &countingSteers{}
	h.r.steerHold = steers
	h.reviewCard(t, "review-token", "G", reviewDraftID)

	h.r.releaseIfClosed(ownedCtx(), h.convID)
	if got := logs.String(); steers.releases != 0 || !strings.Contains(got, "read the card's draft: "+errDraftStoreDown.Error()) {
		t.Fatalf("releases %d, log %q; want none and the draft read's failure logged", steers.releases, got)
	}
	_, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID)
	wantDraftAnswerFailure(t, err)
	if steers.holds != 0 {
		t.Fatalf("holds = %d, want none", steers.holds)
	}
}

// A card of the parked turn before its review in token order, an ask_user card or a review whose
// draft is gone, must not end the scan for expired drafts: the review is still read, and a store
// that is down fails the wake.
func TestAnExpiredDraftScanReadsPastACard(t *testing.T) {
	for name, before := range map[string]func(t *testing.T, h *openHarness){
		"ask_user":   func(t *testing.T, h *openHarness) { h.askCard(t, "a-ask", "E") },
		"gone draft": func(t *testing.T, h *openHarness) { h.draftCard(t, "a-gone", "E") },
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t, "A", "G", "D", "E")
			h.r.messageDrafts = unreachableDrafts(t)
			steers := &countingSteers{}
			h.r.steerHold = steers
			h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
			before(t, h)
			h.reviewCard(t, "b-review", "D", reviewDraftID)
			_, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID)
			wantDraftAnswerFailure(t, err)
			if steers.holds != 0 {
				t.Fatalf("holds = %d, want none", steers.holds)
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
	_, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID)
	wantDraftAnswerFailure(t, err)
	if steers.holds != 0 {
		t.Fatalf("holds = %d, want none", steers.holds)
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
// unknown, and answering an older one could strand it. The wake fails on the records' error, not on
// a draft read.
func TestUnreadableRecordsAnswerNoDraft(t *testing.T) {
	h := newOpenHarness(t)
	h.r.messageDrafts = unreachableDrafts(t)
	h.r.toolApprovals = failingRecords{recordStore: h.records, openErr: errRead}
	h.reviewCard(t, "review-token", "G", reviewDraftID)
	if _, err := h.r.holdBehindParkedTurn(ownedCtx(), h.convID); !errors.Is(err, errRead) {
		t.Fatalf("holdBehindParkedTurn = %v, want the records' read error before any draft is read", err)
	}
}
