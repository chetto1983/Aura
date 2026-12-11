package runner

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/conversations"
)

const (
	defaultConversationProjectionPageSize = 100
	conversationProjectionQueueSize       = 64
	conversationProjectionAttempts        = 3
	conversationProjectionWorkTimeout     = 30 * time.Second
)

// ConversationProjectionSource is the PostgreSQL-authoritative replay feed: the identity's
// turns for the reconcile, one conversation's for an offer.
type ConversationProjectionSource interface {
	ListProjectionTurns(context.Context, string, conversations.ProjectionCursor, int) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error)
	ListConversationProjectionTurns(context.Context, string, string, int, int) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error)
}

type projectionPage func(context.Context, conversations.ProjectionCursor) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error)

type conversationProjectionTombstoneSource interface {
	ListProjectionTombstones(context.Context, string, string, int) ([]conversations.ProjectionTombstone, string, error)
}

// ConversationProjectionSink is the rebuildable derived graph boundary.
//
// ProjectedThroughSeq is a READ on that boundary, and it is here rather than in its own
// interface because the same tenant resolution answers it: the context ladder needs to
// know how far a conversation reached the graph before it tells the model a dropped span
// is still readable there.
type ConversationProjectionSink interface {
	ApplyConversationProjection(context.Context, arcadedb.ConversationProjection) error
	ProjectedThroughSeq(ctx context.Context, identityID, conversationID string) (int, error)
	DeleteConversationProjection(context.Context, string, string) error
	DeleteIdentityConversationProjections(context.Context, string) error
	PruneConversationProjections(context.Context, string, []string) error
}

// ProjectedThroughSeq asks the sink how far this conversation reached the graph, for the
// context ladder's offload pointer. It is fail-soft on purpose and answers 0 for a nil
// projector, a missing identity, or any error: 0 means "claim nothing", so a projection
// this call could not read costs a silent drop rather than a pointer at turns the graph
// may not hold.
func (p *ConversationProjector) ProjectedThroughSeq(
	ctx context.Context,
	identityID, conversationID string,
) int {
	if p == nil || p.sink == nil || strings.TrimSpace(identityID) == "" ||
		strings.TrimSpace(conversationID) == "" {
		return 0
	}
	through, err := p.sink.ProjectedThroughSeq(ctx, identityID, conversationID)
	if err != nil {
		return 0
	}
	return max(through, 0)
}

type conversationProjectionOffer struct {
	identityID     string
	conversationID string
}

// conversationReplay is what the worker remembers of a conversation it wrote: where its
// next replay starts, and the write that last touched it.
type conversationReplay struct {
	lastUserSeq int
	lastSeq     int
	written     uint64
}

// from is the seq the next replay starts at. The last user turn is included because the
// run writes its decision onto that row after the row's own offer; a conversation with no
// user turn has nothing to rewrite, so only what is new is read.
func (r conversationReplay) from() int {
	if r.lastUserSeq > 0 {
		return r.lastUserSeq
	}
	return r.lastSeq + 1
}

// ConversationProjector moves ordered authoritative pages into the derived graph.
type ConversationProjector struct {
	source   ConversationProjectionSource
	sink     ConversationProjectionSink
	pageSize int

	queue      chan conversationProjectionOffer
	workerDone chan struct{}

	mu      sync.Mutex
	closed  bool
	pending int
	drained chan struct{}
	lastErr error
	once    sync.Once

	// write serializes the graph writes, and guards writes and replays. A prune landing
	// inside a page the worker applies deletes the Conversation vertex, and the rest of the
	// page re-creates turns no later prune finds: a hard-deleted conversation would stay
	// recallable for good. writes counts the worker's pages, so a reconcile can tell which
	// conversations were written after its replay started.
	write   sync.Mutex
	writes  uint64
	replays map[conversationProjectionOffer]conversationReplay
}

// NewConversationProjector binds an authoritative source to one derived sink.
func NewConversationProjector(source ConversationProjectionSource, sink ConversationProjectionSink, pageSize int) *ConversationProjector {
	if pageSize <= 0 {
		pageSize = defaultConversationProjectionPageSize
	}
	drained := make(chan struct{})
	close(drained)
	p := &ConversationProjector{
		source: source, sink: sink, pageSize: pageSize,
		queue:      make(chan conversationProjectionOffer, conversationProjectionQueueSize),
		workerDone: make(chan struct{}), drained: drained,
		replays: make(map[conversationProjectionOffer]conversationReplay),
	}
	go p.run()
	return p
}

// projectConversation replays one conversation from where its last replay left it, or
// from its first turn after a restart (prd.md §10, 2026-12-11). Each applied page moves
// that start, so a retry resumes rather than restarting at seq 0.
func (p *ConversationProjector) projectConversation(ctx context.Context, identityID, conversationID string) error {
	if err := p.validate(identityID); err != nil {
		return err
	}
	if strings.TrimSpace(conversationID) == "" {
		return fmt.Errorf("runner: conversation projection requires conversation id")
	}
	key := conversationProjectionOffer{identityID: identityID, conversationID: conversationID}
	p.write.Lock()
	start := conversations.ProjectionCursor{ConversationID: conversationID, Seq: p.replays[key].from() - 1}
	p.write.Unlock()
	page := func(ctx context.Context, after conversations.ProjectionCursor) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
		return p.source.ListConversationProjectionTurns(ctx, identityID, conversationID, after.Seq, p.pageSize)
	}
	applied := func(turns []conversations.ProjectionTurn) {
		p.writes++
		replay := p.replays[key]
		replay.written = p.writes
		for _, turn := range turns {
			replay.lastSeq = max(replay.lastSeq, turn.Seq)
			if turn.Role == "user" {
				replay.lastUserSeq = max(replay.lastUserSeq, turn.Seq)
			}
		}
		p.replays[key] = replay
	}
	if err := p.replay(ctx, identityID, start, page, applied); err != nil {
		return fmt.Errorf("runner: project conversation: %w", err)
	}
	return nil
}

// replay applies every page after start, until a page reads no row. A page whose rows were
// all ineligible still moves the cursor, so it does not end the replay. applied runs under
// the write lock once its page is in the graph.
func (p *ConversationProjector) replay(
	ctx context.Context,
	identityID string,
	cursor conversations.ProjectionCursor,
	page projectionPage,
	applied func([]conversations.ProjectionTurn),
) error {
	for {
		turns, next, err := page(ctx, cursor)
		if err != nil {
			return err
		}
		if next == cursor {
			if len(turns) > 0 {
				return fmt.Errorf("source cursor did not advance")
			}
			return nil
		}
		if err := p.applyPage(ctx, identityID, turns, applied); err != nil {
			return err
		}
		cursor = next
	}
}

func (p *ConversationProjector) applyPage(
	ctx context.Context,
	identityID string,
	turns []conversations.ProjectionTurn,
	applied func([]conversations.ProjectionTurn),
) error {
	p.write.Lock()
	defer p.write.Unlock()
	if err := p.applyTurns(ctx, identityID, turns); err != nil {
		return err
	}
	if applied != nil {
		applied(turns)
	}
	return nil
}

func (p *ConversationProjector) applyTurns(
	ctx context.Context,
	identityID string,
	turns []conversations.ProjectionTurn,
) error {
	projections := make([]arcadedb.ConversationProjection, 0)
	byConversation := make(map[string]int)
	for _, turn := range turns {
		if turn.IdentityID != identityID {
			return fmt.Errorf("runner: projection source returned foreign identity %q", turn.IdentityID)
		}
		index, ok := byConversation[turn.ConversationID]
		if !ok {
			index = len(projections)
			byConversation[turn.ConversationID] = index
			projections = append(projections, arcadedb.ConversationProjection{
				IdentityID: identityID, ConversationID: turn.ConversationID,
			})
		}
		projections[index].Turns = append(projections[index].Turns, arcadedb.ConversationTurnProjection{
			IdentityID: turn.IdentityID, ConversationID: turn.ConversationID,
			Seq: turn.Seq, Role: turn.Role, Content: turn.Content,
			ContentHash: turn.ContentHash, OccurredAt: turn.OccurredAt, SourceRef: turn.SourceRef,
			Decision: arcadedb.TurnDecision(turn.Decision),
		})
	}
	for _, projection := range projections {
		if err := p.sink.ApplyConversationProjection(ctx, projection); err != nil {
			return fmt.Errorf("runner: apply conversation projection %s: %w", projection.ConversationID, err)
		}
	}
	return nil
}

func (p *ConversationProjector) validate(identityID string) error {
	if p == nil || p.source == nil || p.sink == nil {
		return fmt.Errorf("runner: conversation projector is not initialized")
	}
	if strings.TrimSpace(identityID) == "" {
		return fmt.Errorf("runner: conversation projection identity must be non-empty")
	}
	return nil
}

// OfferConversation schedules fail-soft projection work for one conversation. A
// full queue returns false immediately; reconciliation remains the recovery path.
func (p *ConversationProjector) OfferConversation(identityID, conversationID string) bool {
	if p == nil || strings.TrimSpace(identityID) == "" || strings.TrimSpace(conversationID) == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false
	}
	select {
	case p.queue <- conversationProjectionOffer{identityID: identityID, conversationID: conversationID}:
		if p.pending == 0 {
			p.drained = make(chan struct{})
			p.lastErr = nil
		}
		p.pending++
		return true
	default:
		return false
	}
}

func (p *ConversationProjector) run() {
	defer close(p.workerDone)
	for offer := range p.queue {
		err := p.projectOffer(offer)
		p.completeOffer(err)
	}
}

func (p *ConversationProjector) projectOffer(offer conversationProjectionOffer) error {
	var err error
	for attempt := range conversationProjectionAttempts {
		ctx, cancel := context.WithTimeout(context.Background(), conversationProjectionWorkTimeout)
		err = p.projectConversation(ctx, offer.identityID, offer.conversationID)
		cancel()
		if err == nil {
			return nil
		}
		if attempt+1 < conversationProjectionAttempts {
			timer := time.NewTimer(time.Duration(attempt+1) * 10 * time.Millisecond)
			<-timer.C
		}
	}
	return err
}

func (p *ConversationProjector) completeOffer(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		p.lastErr = errors.Join(p.lastErr, err)
	}
	p.pending--
	if p.pending == 0 {
		close(p.drained)
	}
}

// Flush waits for every accepted offer and reports projection failures, leaving the
// projector open. Production only drains on shutdown, through Close; Flush is the seam
// the tests use to wait for the worker mid-run and then keep offering.
func (p *ConversationProjector) Flush(ctx context.Context) error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	drained := p.drained
	p.mu.Unlock()
	select {
	case <-ctx.Done():
		return fmt.Errorf("runner: flush conversation projection: %w", ctx.Err())
	case <-drained:
		p.mu.Lock()
		err := p.lastErr
		p.mu.Unlock()
		return err
	}
}

// Reconcile replays PostgreSQL from the beginning and prunes absent graph records.
func (p *ConversationProjector) Reconcile(ctx context.Context, identityID string) error {
	if err := p.validate(identityID); err != nil {
		return err
	}
	p.write.Lock()
	started := p.writes
	p.write.Unlock()
	live := make(map[string]struct{})
	page := func(ctx context.Context, after conversations.ProjectionCursor) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
		turns, next, err := p.source.ListProjectionTurns(ctx, identityID, after, p.pageSize)
		for _, turn := range turns {
			live[turn.ConversationID] = struct{}{}
		}
		return turns, next, err
	}
	if err := p.replay(ctx, identityID, conversations.ProjectionCursor{}, page, nil); err != nil {
		return fmt.Errorf("runner: reconcile conversation projection: %w", err)
	}
	if tombstones, ok := p.source.(conversationProjectionTombstoneSource); ok {
		if err := p.applyTombstones(ctx, identityID, tombstones); err != nil {
			return err
		}
	}
	return p.prune(ctx, identityID, live, started)
}

// prune removes the graph's conversations the replay did not read. One the worker wrote
// after the replay started may be newer than that read, so it stays until the next
// reconcile; a pruned one loses its replay start, and its next offer replays it whole.
func (p *ConversationProjector) prune(ctx context.Context, identityID string, live map[string]struct{}, started uint64) error {
	p.write.Lock()
	defer p.write.Unlock()
	for key, replay := range p.replays {
		if _, ok := live[key.conversationID]; ok || key.identityID != identityID {
			continue
		}
		if replay.written > started {
			live[key.conversationID] = struct{}{}
			continue
		}
		delete(p.replays, key)
	}
	liveIDs := slices.Sorted(maps.Keys(live))
	if err := p.sink.PruneConversationProjections(ctx, identityID, liveIDs); err != nil {
		return fmt.Errorf("runner: prune conversation projections: %w", err)
	}
	return nil
}

func (p *ConversationProjector) applyTombstones(
	ctx context.Context,
	identityID string,
	source conversationProjectionTombstoneSource,
) error {
	after := ""
	for {
		tombstones, next, err := source.ListProjectionTombstones(ctx, identityID, after, p.pageSize)
		if err != nil {
			return fmt.Errorf("runner: list conversation projection tombstones: %w", err)
		}
		for _, tombstone := range tombstones {
			if tombstone.IdentityID != identityID {
				return fmt.Errorf("runner: projection tombstone returned foreign identity %q", tombstone.IdentityID)
			}
			if err := p.DeleteConversation(ctx, identityID, tombstone.ConversationID); err != nil {
				return err
			}
		}
		if len(tombstones) == 0 {
			return nil
		}
		if next == after {
			return fmt.Errorf("runner: conversation projection tombstone cursor did not advance")
		}
		after = next
	}
}

// DeleteConversation removes one derived projection idempotently.
func (p *ConversationProjector) DeleteConversation(ctx context.Context, identityID, conversationID string) error {
	if err := p.validate(identityID); err != nil {
		return err
	}
	if strings.TrimSpace(conversationID) == "" {
		return fmt.Errorf("runner: delete conversation projection requires conversation id")
	}
	p.write.Lock()
	defer p.write.Unlock()
	delete(p.replays, conversationProjectionOffer{identityID: identityID, conversationID: conversationID})
	return p.sink.DeleteConversationProjection(ctx, identityID, conversationID)
}

// DeleteIdentity removes every derived conversation for an identity.
func (p *ConversationProjector) DeleteIdentity(ctx context.Context, identityID string) error {
	if err := p.validate(identityID); err != nil {
		return err
	}
	p.write.Lock()
	defer p.write.Unlock()
	maps.DeleteFunc(p.replays, func(key conversationProjectionOffer, _ conversationReplay) bool {
		return key.identityID == identityID
	})
	return p.sink.DeleteIdentityConversationProjections(ctx, identityID)
}

// Close drains accepted work and joins the ordered worker.
func (p *ConversationProjector) Close(ctx context.Context) error {
	if p == nil {
		return nil
	}
	p.once.Do(func() {
		p.mu.Lock()
		p.closed = true
		close(p.queue)
		p.mu.Unlock()
	})
	select {
	case <-ctx.Done():
		return fmt.Errorf("runner: close conversation projector: %w", ctx.Err())
	case <-p.workerDone:
		p.mu.Lock()
		err := p.lastErr
		p.mu.Unlock()
		return err
	}
}
