package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
)

func TestConversationProjectionTracer(t *testing.T) {
	const content = "Remember the blue notebook"
	sum := sha256.Sum256([]byte(content))
	contentHash := hex.EncodeToString(sum[:])
	source := tracerProjectionSource{turns: []conversations.ProjectionTurn{{
		IdentityID: "identity-a", ConversationID: "conversation-1", Seq: 1,
		Role: "user", Content: content, ContentHash: contentHash,
		OccurredAt: time.Date(2026, 8, 31, 12, 0, 0, 0, time.UTC),
		SourceRef:  "postgres://conversation/conversation-1/turn/1",
	}}}
	var commandCount int
	var turnParams map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var payload struct {
			Command string         `json:"command"`
			Params  map[string]any `json:"params"`
		}
		_ = json.Unmarshal(raw, &payload)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/query/aura" {
			_, _ = io.WriteString(w, `{"result":[]}`) // a first projection finds no stored vector
			return
		}
		if strings.Contains(payload.Command, "content_hash = :content_hash") {
			turnParams = payload.Params
		}
		if payload.Command != "" {
			commandCount++
		}
		_, _ = io.WriteString(w, `{"result":[]}`)
	}))
	t.Cleanup(server.Close)
	sink, err := arcadedb.New(arcadedb.Config{BaseURL: server.URL, Database: "aura", User: "root"})
	if err != nil {
		t.Fatalf("arcadedb.New: %v", err)
	}
	projector := NewConversationProjector(source, sink, 16)
	t.Cleanup(func() { _ = projector.Close(context.Background()) })

	if err := projector.projectConversation(context.Background(), "identity-a", "conversation-1"); err != nil {
		t.Fatalf("projectConversation: %v", err)
	}
	if commandCount != 6 {
		t.Fatalf("ArcadeDB commands = %d, want conversation upsert, turn upsert (vector cleared in the same"+
			" statement), HAS_TURN, NEXT_TURN, INITIATED_BY, then the watermark", commandCount)
	}
	if turnParams["content"] != content || turnParams["source_ref"] != "postgres://conversation/conversation-1/turn/1" {
		t.Fatalf("turn upsert lost content/provenance: %v", turnParams)
	}
}

func TestConversationProjectionReconcileRepairsRestartGapAndEdit(t *testing.T) {
	source := &reconciliationProjectionSource{turns: []conversations.ProjectionTurn{
		testProjectionTurn(1, "restart gap original"),
	}}
	sink := newReconciliationProjectionSink()
	projector := NewConversationProjector(source, sink, 1)
	t.Cleanup(func() { _ = projector.Close(context.Background()) })

	if err := projector.Reconcile(context.Background(), "identity-a"); err != nil {
		t.Fatalf("Reconcile(restart): %v", err)
	}
	if len(sink.turns) != 1 {
		t.Fatalf("restart reconciliation projected %d turns, want 1", len(sink.turns))
	}
	source.replaceContent("restart gap edited")
	if err := projector.Reconcile(context.Background(), "identity-a"); err != nil {
		t.Fatalf("Reconcile(edit): %v", err)
	}
	if len(sink.turns) != 1 {
		t.Fatalf("edit reconciliation duplicated turn: %+v", sink.turns)
	}
	for _, turn := range sink.turns {
		if turn.Content != "restart gap edited" {
			t.Fatalf("edit did not replace derived content: %+v", turn)
		}
	}
}

// The first offer retries its failed page; the second replays from the last user turn the
// first wrote (seq 2). The graph keeps one record per turn and embeds each once.
func TestConversationProjectionQueueRetriesAndFlushesInOrder(t *testing.T) {
	source := &reconciliationProjectionSource{turns: []conversations.ProjectionTurn{
		testProjectionTurn(1, "first committed turn"),
		testProjectionTurn(2, "second committed turn"),
	}}
	sink := newReconciliationProjectionSink()
	sink.failApply = 1
	projector := NewConversationProjector(source, sink, 1)
	// Named results rather than `!offer() || !offer()`, which staticcheck reads as a
	// duplicated expression (SA4000). Semantics are unchanged -- `||` evaluates the second
	// call whenever the first offer succeeded -- and the point is that the bounded queue
	// accepts BOTH offers, not that either one did.
	firstOffer := projector.OfferConversation("identity-a", "conversation-1")
	secondOffer := projector.OfferConversation("identity-a", "conversation-1")
	if !firstOffer || !secondOffer {
		t.Fatal("bounded queue rejected available capacity")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := projector.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := projector.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if projector.OfferConversation("identity-a", "conversation-1") {
		t.Fatal("closed projector accepted work")
	}
	if got := sink.order; !slices.Equal(got, []int{1, 2, 2}) {
		t.Fatalf("projection order = %v, want [1 2 2]", got)
	}
	if len(sink.turns) != 2 || sink.embeds[projectionSinkKey("identity-a", "conversation-1", 1)] != 1 ||
		sink.embeds[projectionSinkKey("identity-a", "conversation-1", 2)] != 1 {
		t.Fatalf("graph holds %d turns, embeds %v, want 2 turns embedded once each", len(sink.turns), sink.embeds)
	}
}

func TestConversationProjectionDeleteConverges(t *testing.T) {
	source := &reconciliationProjectionSource{turns: []conversations.ProjectionTurn{
		testProjectionTurn(1, "delete me"),
	}}
	sink := newReconciliationProjectionSink()
	projector := NewConversationProjector(source, sink, 1)
	t.Cleanup(func() { _ = projector.Close(context.Background()) })
	if err := projector.Reconcile(context.Background(), "identity-a"); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	source.mu.Lock()
	source.turns = nil
	source.mu.Unlock()
	for range 2 {
		if err := projector.Reconcile(context.Background(), "identity-a"); err != nil {
			t.Fatalf("Reconcile(delete): %v", err)
		}
	}
	if len(sink.turns) != 0 {
		t.Fatalf("deleted projection remains: %+v", sink.turns)
	}
}

func newPostCommitProjectionHarness(t *testing.T) (*Runner, *postCommitConversationStore, *postCommitProjectionSource, *reconciliationProjectionSink, context.Context) {
	t.Helper()
	source := &postCommitProjectionSource{}
	store := &postCommitConversationStore{fakeConvStore: newFakeConvStore(), source: source}
	cache := newFakeCacheMetricStore()
	store.cache = cache
	sink := newReconciliationProjectionSink()
	projector := NewConversationProjector(source, sink, 1)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := projector.Close(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("close projector: %v", err)
		}
	})
	r := &Runner{Conv: store, cacheMetrics: cache, conversationProjector: projector}
	ctx := identityctx.WithIdentityID(context.Background(), "identity-a")
	return r, store, source, sink, ctx
}

// Every eligible commit offers its own conversation, after the commit; the replays leave
// one record per turn.
func TestConversationProjectionPostCommit(t *testing.T) {
	r, _, source, sink, ctx := newPostCommitProjectionHarness(t)
	convID := newConvID(t)
	if _, err := r.appendUserTurn(ctx, convID, turnInput{visibleUserMsg: new("first committed turn")}); err != nil {
		t.Fatalf("append first user turn: %v", err)
	}
	if _, err := r.appendUserTurn(ctx, convID, turnInput{visibleUserMsg: new("second committed turn")}); err != nil {
		t.Fatalf("append second user turn: %v", err)
	}
	if err := r.persistAssistantAnswer(ctx, &turnTracker{convID: convID}, &agent.Event{
		LLMResponse: &agent.LLMResponse{Content: "final assistant answer", FinishReason: "stop"},
	}); err != nil {
		t.Fatalf("persist final assistant answer: %v", err)
	}
	flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.conversationProjector.Flush(flushCtx); err != nil {
		t.Fatalf("flush projection: %v", err)
	}
	source.mu.Lock()
	committedAtOffer := append([]int(nil), source.committedAtOffer...)
	source.mu.Unlock()
	if len(committedAtOffer) != 3 {
		t.Fatalf("projection offers = %v, want one per eligible source commit", committedAtOffer)
	}
	for i, committed := range committedAtOffer {
		if committed < i+1 {
			t.Fatalf("offer %d observed only %d committed turns", i+1, committed)
		}
	}
	for seq := 1; seq <= 3; seq++ {
		if _, ok := sink.turn("identity-a", convID, seq); !ok {
			t.Fatalf("turn %d of the conversation never reached the graph", seq)
		}
	}
	if len(sink.turns) != 3 {
		t.Fatalf("graph holds %d turns, want 3", len(sink.turns))
	}

	tr := &turnTracker{convID: convID}
	if err := r.persistEvent(ctx, tr, &agent.Event{LLMResponse: &agent.LLMResponse{Reasoning: "private scratch"}}); err != nil {
		t.Fatalf("persist reasoning event: %v", err)
	}
	for _, event := range []string{agent.ToolInvocationStart, agent.ToolInvocationEnd} {
		if err := r.persistEvent(ctx, tr, &agent.Event{Actions: agent.Actions{
			ToolInvocation: &agent.ToolInvocation{
				Event: event, ToolCallID: "call-1", ToolName: "shell_exec",
				BatchSize: 1, ResultPreview: "tool output", HistoryContent: "tool output",
			},
		}}); err != nil {
			t.Fatalf("persist %s tool event: %v", event, err)
		}
	}
	if err := r.conversationProjector.Flush(flushCtx); err != nil {
		t.Fatalf("flush after ineligible events: %v", err)
	}
	if offers := source.offers(); offers != 3 {
		t.Fatalf("reasoning or tool scaffolding offered projection work: offers=%d, want 3", offers)
	}
}

func TestConversationProjectionFailSoft(t *testing.T) {
	r, store, source, sink, ctx := newPostCommitProjectionHarness(t)
	convID := newConvID(t)
	sink.failApply = conversationProjectionAttempts
	if _, err := r.appendUserTurn(ctx, convID, turnInput{visibleUserMsg: new("durable despite graph failure")}); err != nil {
		t.Fatalf("committed source turn failed because graph failed: %v", err)
	}
	flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.conversationProjector.Flush(flushCtx); err == nil {
		t.Fatal("projection failure was not observable through Flush")
	}
	if got := len(store.turns[convID]); got != 1 {
		t.Fatalf("committed source turns = %d, want 1", got)
	}

	failedSource := &postCommitProjectionSource{}
	failedStore := &postCommitConversationStore{fakeConvStore: newFakeConvStore(), source: failedSource}
	failedStore.appendEr = errors.New("postgres append failed")
	failedProjector := NewConversationProjector(failedSource, newReconciliationProjectionSink(), 1)
	t.Cleanup(func() { _ = failedProjector.Close(context.Background()) })
	failedRunner := &Runner{Conv: failedStore, conversationProjector: failedProjector}
	if _, err := failedRunner.appendUserTurn(ctx, convID, turnInput{visibleUserMsg: new("must not project")}); err == nil {
		t.Fatal("failed PostgreSQL append unexpectedly succeeded")
	}
	if err := failedProjector.Flush(flushCtx); err != nil {
		t.Fatalf("flush after rejected append: %v", err)
	}
	failedSource.mu.Lock()
	failedCalls := failedSource.calls
	failedSource.mu.Unlock()
	if failedCalls != 0 {
		t.Fatalf("failed append offered projection work %d times", failedCalls)
	}
	if source.offers() == 0 {
		t.Fatal("successful source append never reached the projector")
	}
}

func TestConversationProjectorCarriesTheTurnDecision(t *testing.T) {
	decision := conversations.TurnDecision{
		ContextKey: "ctx1:aa", Effort: "high", EffortRequested: "high", EffortSource: "seeds",
		RouteKey: "route1:bb", PolicyVersion: "policy1:cc",
	}
	content := "scrivi uno script che ruota i log"
	sum := sha256.Sum256([]byte(content))
	source := &reconciliationProjectionSource{turns: []conversations.ProjectionTurn{{
		IdentityID: "identity-a", ConversationID: "conversation-1", Seq: 1, Role: "user",
		Content: content, ContentHash: hex.EncodeToString(sum[:]), OccurredAt: time.Now().UTC(),
		SourceRef: "postgres://aura/conversations/conversation-1/turns/1", Decision: decision,
	}}}
	sink := newReconciliationProjectionSink()
	projector := NewConversationProjector(source, sink, 16)
	t.Cleanup(func() { _ = projector.Close(context.Background()) })

	if err := projector.projectConversation(context.Background(), "identity-a", "conversation-1"); err != nil {
		t.Fatalf("projectConversation: %v", err)
	}
	if got := sink.turns["identity-a/conversation-1/1"].Decision; got != arcadedb.TurnDecision(decision) {
		t.Fatalf("projected decision = %+v, want %+v", got, decision)
	}
}
