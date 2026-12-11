package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/conversations"
)

// The lab VM's shape: the scheduled-task conversation is a UUIDv5 that sorts above every
// UUIDv7 chat, so a cursor parked on it by the reconcile hid every newer chat.
const (
	v5ScheduledConversation = "03b9c7c2-eb3f-5583-9c1e-6f1d2a3b4c5d"
	v7ChatConversation      = "01a26e4b-7c3d-7f00-8a00-000000000001"
	v7OlderConversation     = "01a26e4b-0000-7f00-8a00-000000000001"
)

func conversationTurn(conversationID string, seq int, content string) conversations.ProjectionTurn {
	turn := testProjectionTurn(seq, content)
	turn.ConversationID = conversationID
	return turn
}

func newOfferHarness(t *testing.T, pageSize int, turns ...conversations.ProjectionTurn) (*ConversationProjector, *reconciliationProjectionSource, *reconciliationProjectionSink) {
	t.Helper()
	source := &reconciliationProjectionSource{turns: turns}
	sink := newReconciliationProjectionSink()
	projector := NewConversationProjector(source, sink, pageSize)
	t.Cleanup(func() { _ = projector.Close(context.Background()) })
	return projector, source, sink
}

func offerAndFlush(t *testing.T, projector *ConversationProjector, conversationID string) error {
	t.Helper()
	if !projector.OfferConversation("identity-a", conversationID) {
		t.Fatalf("offer for %s refused", conversationID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return projector.Flush(ctx)
}

func requireProjected(t *testing.T, sink *reconciliationProjectionSink, conversationID string, seqs ...int) {
	t.Helper()
	for _, seq := range seqs {
		if _, ok := sink.turn("identity-a", conversationID, seq); !ok {
			t.Fatalf("turn %d of %s is not in the graph", seq, conversationID)
		}
	}
}

func TestConversationProjectionOfferReachesAConversationSortingBelowTheLast(t *testing.T) {
	projector, source, sink := newOfferHarness(t, 1,
		conversationTurn(v5ScheduledConversation, 1, "scheduled digest"),
		conversationTurn(v7ChatConversation, 1, "first chat question"),
	)
	if err := projector.Reconcile(context.Background(), "identity-a"); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	source.add(conversationTurn(v7ChatConversation, 2, "the new chat answer"))
	if err := offerAndFlush(t, projector, v7ChatConversation); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	requireProjected(t, sink, v7ChatConversation, 2)
}

func TestConversationProjectionOfferReachesANewTurnOfAnOlderConversation(t *testing.T) {
	projector, source, sink := newOfferHarness(t, 1,
		conversationTurn(v7OlderConversation, 1, "an old chat"),
		conversationTurn(v7ChatConversation, 1, "a newer chat"),
	)
	if err := projector.Reconcile(context.Background(), "identity-a"); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	source.add(conversationTurn(v7OlderConversation, 2, "back to the old chat"))
	if err := offerAndFlush(t, projector, v7OlderConversation); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	requireProjected(t, sink, v7OlderConversation, 2)
}

func TestConversationProjectionOfferPagesToTheEndOfItsConversationOnly(t *testing.T) {
	projector, _, sink := newOfferHarness(t, 1,
		conversationTurn(v7OlderConversation, 1, "below"),
		conversationTurn(v7ChatConversation, 1, "one"),
		conversationTurn(v7ChatConversation, 2, "two"),
		conversationTurn(v7ChatConversation, 3, "three"),
		conversationTurn(v5ScheduledConversation, 1, "above"),
	)
	if err := offerAndFlush(t, projector, v7ChatConversation); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	requireProjected(t, sink, v7ChatConversation, 1, 2, 3)
	if len(sink.turns) != 3 {
		t.Fatalf("graph holds %d turns, want only the offered conversation's 3", len(sink.turns))
	}
}

// A decision is written onto the user row after that row's own offer, and nothing else
// rewrites a turn at its seq: the next offer must carry both a new content and a decision.
func TestConversationProjectionOfferReappliesASameSeqRewrite(t *testing.T) {
	projector, source, sink := newOfferHarness(t, 1, conversationTurn(v7ChatConversation, 1, "draft"))
	if err := offerAndFlush(t, projector, v7ChatConversation); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	decision := conversations.TurnDecision{ContextKey: "ctx1:aa", Effort: "low", EffortSource: "seeds"}
	source.mu.Lock()
	sum := sha256.Sum256([]byte("final"))
	source.turns[0].Content, source.turns[0].ContentHash = "final", hex.EncodeToString(sum[:])
	source.turns[0].Decision = decision
	source.mu.Unlock()
	if err := offerAndFlush(t, projector, v7ChatConversation); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	turn, _ := sink.turn("identity-a", v7ChatConversation, 1)
	if turn.Content != "final" || turn.Decision != arcadedb.TurnDecision(decision) {
		t.Fatalf("graph turn = %q %+v, want the rewritten content and decision", turn.Content, turn.Decision)
	}
	if embeds := sink.embeds[projectionSinkKey("identity-a", v7ChatConversation, 1)]; embeds != 2 {
		t.Fatalf("embeds = %d, want one per content", embeds)
	}
}

type failingSeqSink struct {
	*reconciliationProjectionSink
	seq   int
	times int
}

func (s *failingSeqSink) ApplyConversationProjection(ctx context.Context, p arcadedb.ConversationProjection) error {
	if s.times > 0 && slices.ContainsFunc(p.Turns, func(turn arcadedb.ConversationTurnProjection) bool { return turn.Seq == s.seq }) {
		s.times--
		return errors.New("arcadedb unavailable")
	}
	return s.reconciliationProjectionSink.ApplyConversationProjection(ctx, p)
}

func TestConversationProjectionOfferNeverSkipsPastAFailedWrite(t *testing.T) {
	source := &reconciliationProjectionSource{turns: []conversations.ProjectionTurn{
		conversationTurn(v7ChatConversation, 1, "one"),
		conversationTurn(v7ChatConversation, 2, "two"),
		conversationTurn(v7ChatConversation, 3, "three"),
	}}
	sink := &failingSeqSink{reconciliationProjectionSink: newReconciliationProjectionSink(), seq: 2, times: conversationProjectionAttempts}
	projector := NewConversationProjector(source, sink, 1)
	t.Cleanup(func() { _ = projector.Close(context.Background()) })
	if err := offerAndFlush(t, projector, v7ChatConversation); err == nil {
		t.Fatal("a write that failed every attempt was not reported")
	}
	if _, ok := sink.turn("identity-a", v7ChatConversation, 3); ok {
		t.Fatal("the replay went past the failed turn")
	}
	if err := offerAndFlush(t, projector, v7ChatConversation); err != nil {
		t.Fatalf("Flush after recovery: %v", err)
	}
	requireProjected(t, sink.reconciliationProjectionSink, v7ChatConversation, 1, 2, 3)
}

func TestConversationProjectionOfferAfterARestartReplaysTheWholeConversation(t *testing.T) {
	before, source, sink := newOfferHarness(t, 2, conversationTurn(v7ChatConversation, 1, "before the restart"))
	if err := offerAndFlush(t, before, v7ChatConversation); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := before.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	source.add(conversationTurn(v7ChatConversation, 2, "committed in the crash window"))
	source.add(conversationTurn(v7ChatConversation, 3, "after the restart"))
	after := NewConversationProjector(source, sink, 2)
	t.Cleanup(func() { _ = after.Close(context.Background()) })
	if err := offerAndFlush(t, after, v7ChatConversation); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	requireProjected(t, sink, v7ChatConversation, 1, 2, 3)
}

func TestConversationProjectionOfferBoundaries(t *testing.T) {
	projector, _, sink := newOfferHarness(t, 1, conversationTurn(v7ChatConversation, 1, "present"))
	if projector.OfferConversation("identity-a", " ") || projector.OfferConversation("", v7ChatConversation) {
		t.Fatal("an offer without an identity or a conversation was queued")
	}
	if err := offerAndFlush(t, projector, v5ScheduledConversation); err != nil {
		t.Fatalf("an empty conversation's offer: %v", err)
	}
	if len(sink.turns) != 0 {
		t.Fatalf("an empty conversation's offer wrote %d turns", len(sink.turns))
	}
}

// Offers racing each other and the minute reconcile share no projector state beyond the
// queue; each turn ends in the graph once and is embedded once. The chat exists before the
// first reconcile: a reconcile that read its pages before a conversation's first turn prunes
// what an offer wrote meanwhile, and the next offer writes and embeds it again.
func TestConversationProjectionOffersRacingEachOtherAndReconcile(t *testing.T) {
	projector, source, sink := newOfferHarness(t, 2,
		conversationTurn(v5ScheduledConversation, 1, "digest"),
		conversationTurn(v7ChatConversation, 1, "turn 1"),
	)
	const turns = 20
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 5 {
			if err := projector.Reconcile(context.Background(), "identity-a"); err != nil {
				t.Errorf("Reconcile: %v", err)
			}
		}
	})
	for range 2 {
		wg.Go(func() {
			for range turns {
				projector.OfferConversation("identity-a", v7ChatConversation)
			}
		})
	}
	for seq := 2; seq <= turns; seq++ {
		source.add(conversationTurn(v7ChatConversation, seq, "turn "+strconv.Itoa(seq)))
		projector.OfferConversation("identity-a", v7ChatConversation)
	}
	wg.Wait()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := projector.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := offerAndFlush(t, projector, v7ChatConversation); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	for seq := 1; seq <= turns; seq++ {
		key := projectionSinkKey("identity-a", v7ChatConversation, seq)
		if _, ok := sink.turns[key]; !ok || sink.embeds[key] != 1 {
			t.Fatalf("turn %d: in graph %t, embedded %d times, want once", seq, ok, sink.embeds[key])
		}
	}
}
