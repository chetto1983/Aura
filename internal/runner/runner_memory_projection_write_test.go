package runner

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/conversations"
)

func roleTurn(conversationID string, seq int, role string) conversations.ProjectionTurn {
	turn := conversationTurn(conversationID, seq, role+" turn "+conversationID)
	turn.Role = role
	return turn
}

// overlapSink counts graph writes that run while another is in flight.
type overlapSink struct {
	*reconciliationProjectionSink
	inside   atomic.Int32
	overlaps atomic.Int32
}

func (s *overlapSink) enter() func() {
	if s.inside.Add(1) > 1 {
		s.overlaps.Add(1)
	}
	time.Sleep(200 * time.Microsecond)
	return func() { s.inside.Add(-1) }
}

func (s *overlapSink) ApplyConversationProjection(ctx context.Context, p arcadedb.ConversationProjection) error {
	defer s.enter()()
	return s.reconciliationProjectionSink.ApplyConversationProjection(ctx, p)
}

func (s *overlapSink) PruneConversationProjections(ctx context.Context, identityID string, live []string) error {
	defer s.enter()()
	return s.reconciliationProjectionSink.PruneConversationProjections(ctx, identityID, live)
}

// A prune that lands inside a page the worker is applying deletes the vertex, and the rest
// of the page re-creates turns no later prune can find: the graph writes take turns.
func TestConversationProjectionPruneNeverLandsInsideAnApply(t *testing.T) {
	turns := []conversations.ProjectionTurn{conversationTurn(v5ScheduledConversation, 1, "digest")}
	for seq := 1; seq <= 10; seq++ {
		turns = append(turns, conversationTurn(v7ChatConversation, seq, "turn"))
	}
	source := &reconciliationProjectionSource{turns: turns}
	sink := &overlapSink{reconciliationProjectionSink: newReconciliationProjectionSink()}
	projector := NewConversationProjector(source, sink, 1)
	t.Cleanup(func() { _ = projector.Close(context.Background()) })
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 10 {
			if err := projector.Reconcile(context.Background(), "identity-a"); err != nil {
				t.Errorf("Reconcile: %v", err)
			}
		}
	})
	for range 10 {
		projector.OfferConversation("identity-a", v7ChatConversation)
	}
	wg.Wait()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := projector.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if overlaps := sink.overlaps.Load(); overlaps != 0 {
		t.Fatalf("%d graph writes ran inside another", overlaps)
	}
}

// gatedSource holds the reconcile's last, empty page until the test releases it, so a
// conversation can appear, and be written by the worker, after the reconcile's read.
type gatedSource struct {
	*reconciliationProjectionSource
	once    sync.Once
	read    chan struct{}
	release chan struct{}
}

func (s *gatedSource) ListProjectionTurns(
	ctx context.Context,
	identityID string,
	after conversations.ProjectionCursor,
	limit int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	turns, next, err := s.reconciliationProjectionSource.ListProjectionTurns(ctx, identityID, after, limit)
	if len(turns) == 0 {
		s.once.Do(func() {
			close(s.read)
			<-s.release
		})
	}
	return turns, next, err
}

func TestConversationProjectionReconcileSparesAConversationTheWorkerWroteMeanwhile(t *testing.T) {
	source := &gatedSource{
		reconciliationProjectionSource: &reconciliationProjectionSource{turns: []conversations.ProjectionTurn{
			conversationTurn(v5ScheduledConversation, 1, "digest"),
		}},
		read: make(chan struct{}), release: make(chan struct{}),
	}
	sink := newReconciliationProjectionSink()
	projector := NewConversationProjector(source, sink, 10)
	t.Cleanup(func() { _ = projector.Close(context.Background()) })
	reconciled := make(chan error, 1)
	go func() { reconciled <- projector.Reconcile(context.Background(), "identity-a") }()
	<-source.read

	source.add(conversationTurn(v7ChatConversation, 1, "a chat opened during the reconcile"))
	if err := offerAndFlush(t, projector, v7ChatConversation); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	close(source.release)
	if err := <-reconciled; err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	requireProjected(t, sink, v7ChatConversation, 1)
	if embeds := sink.embeds[projectionSinkKey("identity-a", v7ChatConversation, 1)]; embeds != 1 {
		t.Fatalf("embeds = %d, want 1", embeds)
	}
}

// An offer replays from the last user turn it wrote, which a decision may still rewrite,
// not from seq 0; a conversation with no user turn replays only what is new.
func TestConversationProjectionOfferReplaysFromTheLastUserTurn(t *testing.T) {
	projector, source, sink := newOfferHarness(t, 2,
		roleTurn(v7ChatConversation, 1, "user"), roleTurn(v7ChatConversation, 2, "assistant"),
		roleTurn(v7ChatConversation, 3, "user"), roleTurn(v7ChatConversation, 4, "assistant"),
		roleTurn(v5ScheduledConversation, 1, "assistant"), roleTurn(v5ScheduledConversation, 2, "assistant"),
	)
	for _, conversationID := range []string{v7ChatConversation, v5ScheduledConversation} {
		if err := offerAndFlush(t, projector, conversationID); err != nil {
			t.Fatalf("Flush: %v", err)
		}
	}
	source.add(roleTurn(v7ChatConversation, 5, "user"))
	source.add(roleTurn(v5ScheduledConversation, 3, "assistant"))
	sink.mu.Lock()
	sink.order = nil
	sink.mu.Unlock()
	for _, conversationID := range []string{v7ChatConversation, v5ScheduledConversation} {
		if err := offerAndFlush(t, projector, conversationID); err != nil {
			t.Fatalf("Flush: %v", err)
		}
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	if want := []int{3, 4, 5, 3}; !slices.Equal(sink.order, want) {
		t.Fatalf("second offers wrote seqs %v, want the chat from its last user turn and the digest's new turn %v", sink.order, want)
	}
}
