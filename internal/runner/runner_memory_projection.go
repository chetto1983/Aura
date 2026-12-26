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
// turns for the full replay, one conversation's for an offer, and each conversation's highest
// projected seq for the minute pass.
type ConversationProjectionSource interface {
	ListProjectionTurns(context.Context, string, conversations.ProjectionCursor, int) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error)
	ListConversationProjectionTurns(context.Context, string, string, int, int) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error)
	ListProjectionHeads(context.Context, string) (map[string]int, error)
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

// conversationReplay is what the projector remembers of a conversation it wrote: where its
// next replay starts, the highest seq a page read, the write that last touched it, the
// ticket of the latest-read page applied to it, and the lowest row that must be read again
// (rewritten in place, or skipped as stale) with the ticket of that mark.
type conversationReplay struct {
	lastUserSeq int
	lastSeq     int
	read        int
	written     uint64
	ticket      uint64
	dirtyFrom   int
	dirtyMark   uint64
}

// from is the seq the next replay starts at. The last user turn is included because the
// run writes its decision onto that row after the row's own offer; a conversation with no
// user turn has nothing to rewrite, so only what is new is read. A row rewritten below
// that, a teacher label on an earlier question, moves the start down to it.
func (r conversationReplay) from() int {
	start := r.lastSeq + 1
	if r.lastUserSeq > 0 {
		start = r.lastUserSeq
	}
	if r.dirtyFrom > 0 {
		start = min(start, r.dirtyFrom)
	}
	return start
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

	// write serializes the graph writes, and guards the fields below it. A prune landing
	// inside a page the worker applies deletes the Conversation vertex, and the rest of the
	// page re-creates turns no later prune finds: a hard-deleted conversation would stay
	// recallable for good. writes counts the applied pages, so a reconcile can tell which
	// conversations were written after its replay started. tickets counts the page reads, so
	// a page never overwrites a conversation with what it read before another page did.
	write   sync.Mutex
	writes  uint64
	tickets uint64
	replays map[conversationProjectionOffer]conversationReplay
	// fullAt is when each identity's last full replay started, failed or not; fullEvery is how old it
	// may get before the minute pass gives way to the next one.
	fullAt    map[string]time.Time
	fullEvery time.Duration
	now       func() time.Time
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
		replays:   make(map[conversationProjectionOffer]conversationReplay),
		fullAt:    make(map[string]time.Time),
		fullEvery: conversationProjectionFullReplayInterval,
		now:       time.Now,
	}
	go p.run()
	return p
}

// projectConversation replays one conversation from where its last replay left it, or
// from its first turn when the projector never wrote it (prd.md §10, 2026-12-11). Each
// applied page moves that start, so a retry resumes rather than restarting at seq 0.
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
	mark := p.replays[key].dirtyMark
	p.write.Unlock()
	page := func(ctx context.Context, after conversations.ProjectionCursor) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
		return p.source.ListConversationProjectionTurns(ctx, identityID, conversationID, after.Seq, p.pageSize)
	}
	if err := p.replay(ctx, identityID, start, page); err != nil {
		return fmt.Errorf("runner: project conversation: %w", err)
	}
	p.write.Lock()
	defer p.write.Unlock()
	if replay, ok := p.replays[key]; ok && mark != 0 && replay.dirtyMark == mark {
		replay.dirtyFrom, replay.dirtyMark = 0, 0
		p.replays[key] = replay
	}
	return nil
}

// replay applies every page after start, until a page reads no row. A page whose rows were
// all ineligible still moves the cursor, so it does not end the replay.
func (p *ConversationProjector) replay(
	ctx context.Context,
	identityID string,
	cursor conversations.ProjectionCursor,
	page projectionPage,
) error {
	for {
		p.write.Lock()
		p.tickets++
		ticket := p.tickets
		p.write.Unlock()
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
		if err := p.applyPage(ctx, identityID, ticket, turns, next); err != nil {
			return err
		}
		cursor = next
	}
}

// applyPage writes the page's turns, except those of a conversation a later-read page has
// already written: that read is the newer one, of a decision for one. The skipped rows are
// marked to be read again, so the minute pass replays them fresh. Then it records what it
// wrote, which the minute pass and the next offer start from.
func (p *ConversationProjector) applyPage(
	ctx context.Context,
	identityID string,
	ticket uint64,
	turns []conversations.ProjectionTurn,
	next conversations.ProjectionCursor,
) error {
	p.write.Lock()
	defer p.write.Unlock()
	keyOf := func(conversationID string) conversationProjectionOffer {
		return conversationProjectionOffer{identityID: identityID, conversationID: conversationID}
	}
	stale := func(conversationID string) bool { return p.replays[keyOf(conversationID)].ticket > ticket }
	var skipped []conversations.ProjectionTurn
	fresh := slices.DeleteFunc(slices.Clone(turns), func(turn conversations.ProjectionTurn) bool {
		if stale(turn.ConversationID) {
			skipped = append(skipped, turn)
			return true
		}
		return false
	})
	if err := p.applyTurns(ctx, identityID, fresh); err != nil {
		return err
	}
	for _, turn := range skipped {
		p.markDirty(keyOf(turn.ConversationID), turn.Seq)
	}
	p.writes++
	note := func(conversationID string, seq int, role string) {
		replay := p.replays[keyOf(conversationID)]
		replay.written, replay.ticket = p.writes, ticket
		replay.read = max(replay.read, seq)
		if role != "" {
			replay.lastSeq = max(replay.lastSeq, seq)
		}
		if role == "user" {
			replay.lastUserSeq = max(replay.lastUserSeq, seq)
		}
		p.replays[keyOf(conversationID)] = replay
	}
	for _, turn := range fresh {
		note(turn.ConversationID, turn.Seq, turn.Role)
	}
	if next.ConversationID != "" && !stale(next.ConversationID) {
		note(next.ConversationID, next.Seq, "")
	}
	return nil
}

// markDirty records, under the write lock, that the conversation must be read again from
// seq, with a fresh ticket so a replay that started earlier does not clear the mark.
func (p *ConversationProjector) markDirty(key conversationProjectionOffer, seq int) {
	p.tickets++
	replay := p.replays[key]
	if replay.dirtyFrom == 0 || seq < replay.dirtyFrom {
		replay.dirtyFrom = seq
	}
	replay.dirtyMark = p.tickets
	p.replays[key] = replay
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

// OfferRewrite schedules a replay of a conversation whose row seq was rewritten in place, a
// decision or a teacher label, from that row down. The mark stays until a replay that
// started after it succeeds, so a refused or failed offer leaves it to the minute pass.
func (p *ConversationProjector) OfferRewrite(identityID, conversationID string, seq int) bool {
	if p == nil || strings.TrimSpace(identityID) == "" || strings.TrimSpace(conversationID) == "" || seq <= 0 {
		return false
	}
	p.write.Lock()
	p.markDirty(conversationProjectionOffer{identityID: identityID, conversationID: conversationID}, seq)
	p.write.Unlock()
	return p.OfferConversation(identityID, conversationID)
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
	delete(p.fullAt, identityID)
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
