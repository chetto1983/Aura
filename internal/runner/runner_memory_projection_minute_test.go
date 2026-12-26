package runner

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
)

func newMinuteHarness(t *testing.T, turns ...conversations.ProjectionTurn) (*ConversationProjector, *reconciliationProjectionSource, *reconciliationProjectionSink, *projectionClock) {
	t.Helper()
	projector, source, sink := newOfferHarness(t, 10, turns...)
	clock := &projectionClock{at: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	projector.now = clock.Now
	return projector, source, sink, clock
}

func reconcileDue(t *testing.T, projector *ConversationProjector) {
	t.Helper()
	if err := projector.ReconcileDue(context.Background(), "identity-a"); err != nil {
		t.Fatalf("ReconcileDue: %v", err)
	}
}

func sinkWrites(sink *reconciliationProjectionSink) []int {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	return slices.Clone(sink.order)
}

func TestTheMinutePassWritesNothingWhenNothingMoved(t *testing.T) {
	projector, source, sink, _ := newMinuteHarness(t,
		conversationTurn(v7ChatConversation, 1, "question"), conversationTurn(v7OlderConversation, 1, "older question"))
	reconcileDue(t, projector)
	written := sinkWrites(sink)
	reconcileDue(t, projector)
	reconcileDue(t, projector)
	if got := sinkWrites(sink); !slices.Equal(got, written) {
		t.Fatalf("graph writes after two idle passes = %v, want the full replay's %v alone", got, written)
	}
	source.mu.Lock()
	heads := source.heads
	source.mu.Unlock()
	if heads != 2 {
		t.Fatalf("heads read %d times, want once per minute pass", heads)
	}
}

func TestTheMinutePassRepairsATurnNoOfferBrought(t *testing.T) {
	projector, source, sink, _ := newMinuteHarness(t, conversationTurn(v7ChatConversation, 1, "question"))
	reconcileDue(t, projector)
	answer := conversationTurn(v7ChatConversation, 2, "the answer")
	answer.Role = "assistant"
	source.add(answer)
	reconcileDue(t, projector)
	requireProjected(t, sink, v7ChatConversation, 1, 2)
	if got := sinkWrites(sink); !slices.Equal(got, []int{1, 1, 2}) {
		t.Fatalf("graph writes = %v, want the full replay's 1, then 1 and 2 from the last user turn", got)
	}
}

func TestTheMinutePassPrunesAConversationPostgresNoLongerHolds(t *testing.T) {
	projector, source, sink, _ := newMinuteHarness(t,
		conversationTurn(v7ChatConversation, 1, "kept"), conversationTurn(v7OlderConversation, 1, "hard-deleted"))
	reconcileDue(t, projector)
	source.mu.Lock()
	source.turns = slices.DeleteFunc(source.turns, func(turn conversations.ProjectionTurn) bool {
		return turn.ConversationID == v7OlderConversation
	})
	source.mu.Unlock()
	reconcileDue(t, projector)
	if _, ok := sink.turn("identity-a", v7OlderConversation, 1); ok {
		t.Fatal("a conversation PostgreSQL no longer holds stayed in the graph after the minute pass")
	}
	requireProjected(t, sink, v7ChatConversation, 1)
}

func TestARewriteInPlaceWaitsForTheFullReplay(t *testing.T) {
	projector, source, sink, clock := newMinuteHarness(t, testProjectionTurn(1, "original"))
	reconcileDue(t, projector)
	source.replaceContent("rewritten")
	spread := fullReplaySpread("identity-a", conversationProjectionFullReplayInterval)
	clock.advance(conversationProjectionFullReplayInterval - spread - time.Second)
	reconcileDue(t, projector)
	if turn, _ := sink.turn("identity-a", "conversation-1", 1); turn.Content != "original" {
		t.Fatalf("content = %q before the full replay was due, want the minute pass to leave it", turn.Content)
	}
	clock.advance(time.Second)
	reconcileDue(t, projector)
	if turn, _ := sink.turn("identity-a", "conversation-1", 1); turn.Content != "rewritten" {
		t.Fatalf("content = %q once the full replay was due, want the rewrite", turn.Content)
	}
}

// A failed full replay counts as done, or one conversation that always fails would bring
// back a full replay every minute; the minute pass still writes what was never read.
func TestAFailedFullReplayLeavesTheRepairToTheMinutePasses(t *testing.T) {
	projector, source, sink, _ := newMinuteHarness(t, testProjectionTurn(1, "question"))
	sink.mu.Lock()
	sink.failApply = 1
	sink.mu.Unlock()
	if err := projector.ReconcileDue(context.Background(), "identity-a"); err == nil {
		t.Fatal("a full replay whose write failed reported success")
	}
	reconcileDue(t, projector)
	requireProjected(t, sink, "conversation-1", 1)
	source.mu.Lock()
	heads := source.heads
	source.mu.Unlock()
	if heads != 1 {
		t.Fatalf("heads read %d times, want the pass after a failed full replay to be a minute pass", heads)
	}
}

func TestAMinutePassReportsAConversationItCouldNotWriteAndStillPrunes(t *testing.T) {
	projector, source, sink, _ := newMinuteHarness(t,
		testProjectionTurn(1, "question"), conversationTurn(v7OlderConversation, 1, "hard-deleted"))
	reconcileDue(t, projector)
	source.mu.Lock()
	source.turns = slices.DeleteFunc(source.turns, func(turn conversations.ProjectionTurn) bool {
		return turn.ConversationID == v7OlderConversation
	})
	source.mu.Unlock()
	source.add(testProjectionTurn(2, "second question"))
	sink.mu.Lock()
	sink.failApply = 1
	sink.mu.Unlock()
	if err := projector.ReconcileDue(context.Background(), "identity-a"); err == nil {
		t.Fatal("a minute pass whose write failed reported success")
	}
	if _, ok := sink.turn("identity-a", v7OlderConversation, 1); ok {
		t.Fatal("a failed write elsewhere kept a hard-deleted conversation in the graph")
	}
	reconcileDue(t, projector)
	requireProjected(t, sink, "conversation-1", 1, 2)
}

func TestDeletingAnIdentityForgetsItsFullReplay(t *testing.T) {
	projector, source, _, _ := newMinuteHarness(t, testProjectionTurn(1, "question"))
	reconcileDue(t, projector)
	if err := projector.DeleteIdentity(context.Background(), "identity-a"); err != nil {
		t.Fatalf("DeleteIdentity: %v", err)
	}
	reconcileDue(t, projector)
	source.mu.Lock()
	heads := source.heads
	source.mu.Unlock()
	if heads != 0 {
		t.Fatalf("heads read %d times, want a deleted identity's next pass to be a full replay", heads)
	}
}

// heldFullReadSource holds the full replay's first page after reading it, so an offer can
// read and write the same conversation in between.
type heldFullReadSource struct {
	*reconciliationProjectionSource
	read    chan struct{}
	release chan struct{}
	held    bool
}

func (s *heldFullReadSource) ListProjectionTurns(
	ctx context.Context,
	identityID string,
	after conversations.ProjectionCursor,
	limit int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	turns, next, err := s.reconciliationProjectionSource.ListProjectionTurns(ctx, identityID, after, limit)
	if !s.held {
		s.held = true
		close(s.read)
		<-s.release
	}
	return turns, next, err
}

func TestAPageReadEarlierNeverOverwritesOneReadLater(t *testing.T) {
	source := &heldFullReadSource{
		reconciliationProjectionSource: &reconciliationProjectionSource{turns: []conversations.ProjectionTurn{testProjectionTurn(1, "before the decision")}},
		read:                           make(chan struct{}),
		release:                        make(chan struct{}),
	}
	sink := newReconciliationProjectionSink()
	projector := NewConversationProjector(source, sink, 10)
	t.Cleanup(func() { _ = projector.Close(context.Background()) })
	reconciled := make(chan error, 1)
	go func() { reconciled <- projector.Reconcile(context.Background(), "identity-a") }()
	<-source.read
	source.replaceContent("after the decision")
	if err := offerAndFlush(t, projector, "conversation-1"); err != nil {
		t.Fatalf("offer: %v", err)
	}
	close(source.release)
	if err := <-reconciled; err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if turn, _ := sink.turn("identity-a", "conversation-1", 1); turn.Content != "after the decision" {
		t.Fatalf("content = %q, want the later read's, not the held page's", turn.Content)
	}
	projector.write.Lock()
	mark := projector.replays[conversationProjectionOffer{identityID: "identity-a", conversationID: "conversation-1"}].dirtyFrom
	projector.write.Unlock()
	if mark != 1 {
		t.Fatalf("skipped rows marked from %d, want 1, so the minute pass reads them again", mark)
	}
	if err := projector.Reconcile(context.Background(), "identity-a"); err != nil {
		t.Fatalf("Reconcile again: %v", err)
	}
	if turn, _ := sink.turn("identity-a", "conversation-1", 1); turn.Content != "after the decision" {
		t.Fatalf("content = %q after a fresh full replay", turn.Content)
	}
}

func requireDecision(t *testing.T, sink *reconciliationProjectionSink, conversationID string, seq int, source string) {
	t.Helper()
	turn, ok := sink.turn("identity-a", conversationID, seq)
	if !ok || turn.Decision.EffortSource != source {
		t.Fatalf("turn %d of %s carries decision source %q, want %q", seq, conversationID, turn.Decision.EffortSource, source)
	}
}

func labelFirstQuestion(source *reconciliationProjectionSource) {
	source.mu.Lock()
	defer source.mu.Unlock()
	source.turns[0].Decision.EffortSource = "teacher"
}

// The teacher can answer after the next question was asked: the label is on a row below the
// last user turn, where an offer's replay would not start.
func TestARewriteBelowTheLastUserTurnReachesTheGraph(t *testing.T) {
	answer := testProjectionTurn(2, "the answer")
	answer.Role = "assistant"
	projector, source, sink, _ := newMinuteHarness(t, testProjectionTurn(1, "first question"), answer, testProjectionTurn(3, "next question"))
	reconcileDue(t, projector)
	labelFirstQuestion(source)
	if !projector.OfferRewrite("identity-a", "conversation-1", 1) {
		t.Fatal("rewrite offer refused")
	}
	flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := projector.Flush(flushCtx); err != nil {
		t.Fatalf("flush: %v", err)
	}
	requireDecision(t, sink, "conversation-1", 1, "teacher")
	written := sinkWrites(sink)
	reconcileDue(t, projector)
	if got := sinkWrites(sink); !slices.Equal(got, written) {
		t.Fatalf("graph writes after the rewrite's replay = %v, want none: its mark is cleared", got[len(written):])
	}
}

// A rewrite whose offer never ran keeps its mark, and the minute pass replays it.
func TestTheMinutePassReplaysARewriteWhoseOfferWasLost(t *testing.T) {
	projector, source, sink, _ := newMinuteHarness(t, testProjectionTurn(1, "first question"), testProjectionTurn(2, "next question"))
	reconcileDue(t, projector)
	labelFirstQuestion(source)
	projector.write.Lock()
	projector.markDirty(conversationProjectionOffer{identityID: "identity-a", conversationID: "conversation-1"}, 1)
	projector.write.Unlock()
	reconcileDue(t, projector)
	requireDecision(t, sink, "conversation-1", 1, "teacher")
}

func TestTheFullReplaysOfIdentitiesFallDueInDifferentMinutes(t *testing.T) {
	every := conversationProjectionFullReplayInterval
	minutes := make(map[time.Duration]bool)
	for i := range 41 {
		spread := fullReplaySpread("identity-"+strconv.Itoa(i), every)
		if spread < 0 || spread >= every {
			t.Fatalf("spread %s outside [0, %s)", spread, every)
		}
		minutes[spread.Truncate(time.Minute)] = true
	}
	if len(minutes) < 15 {
		t.Fatalf("41 identities fall due in %d distinct minutes of 30, want them spread", len(minutes))
	}
	if fullReplaySpread("identity-a", 0) != 0 {
		t.Fatal("a zero interval spread the replay")
	}
}
