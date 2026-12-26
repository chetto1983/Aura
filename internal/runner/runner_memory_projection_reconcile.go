package runner

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
)

// conversationProjectionFullReplayInterval is how often each identity's projection is
// replayed whole. The minute pass in between replays only what moved.
const conversationProjectionFullReplayInterval = 30 * time.Minute

// Reconcile replays PostgreSQL from the beginning and prunes absent graph records. It is the
// repair path for what the minute pass cannot see: a graph that lost what the projector
// remembers writing, and a row whose content changed in place.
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
	if err := p.replay(ctx, identityID, conversations.ProjectionCursor{}, page); err != nil {
		return fmt.Errorf("runner: reconcile conversation projection: %w", err)
	}
	return p.finishReconcile(ctx, identityID, live, started)
}

// ReconcileDue runs the identity's full replay when it has none yet or its last one started
// fullEvery ago, and the minute pass otherwise. Before 2026-12-26 every minute was a
// full replay: with 24,709 stored turns and nobody active it kept 0.85 of ArcadeDB's cores and
// 0.43 of Aura's busy (`docs/superpowers/verification/2026-12-26-idle-cost.md`).
func (p *ConversationProjector) ReconcileDue(ctx context.Context, identityID string) error {
	if err := p.validate(identityID); err != nil {
		return err
	}
	started := p.now()
	p.write.Lock()
	last, done := p.fullAt[identityID]
	p.write.Unlock()
	if done && started.Sub(last) < p.fullEvery {
		return p.reconcileChanges(ctx, identityID)
	}
	// A failed full replay counts as done too: one conversation that always fails would
	// otherwise bring back a full replay every minute. The minute passes still replay every
	// conversation the projector has not read, so a boot whose full replay failed recovers.
	err := p.Reconcile(ctx, identityID)
	if !done {
		started = started.Add(-fullReplaySpread(identityID, p.fullEvery))
	}
	p.write.Lock()
	p.fullAt[identityID] = started
	p.write.Unlock()
	return err
}

// fullReplaySpread backdates the boot replay of each identity by a fixed share of the interval,
// so the later replays fall due in different minutes. Measured 2026-12-26 with every identity
// due together: 41 full replays took about 65 s at the old per-minute cost, every 30 minutes.
func fullReplaySpread(identityID string, every time.Duration) time.Duration {
	if every <= 0 {
		return 0
	}
	sum := fnv.New64a()
	_, _ = sum.Write([]byte(identityID))
	return time.Duration(sum.Sum64() % uint64(every))
}

// reconcileChanges is the minute pass: it replays, from its last user turn or its lowest
// marked row, each conversation whose highest projected seq in PostgreSQL is past the highest
// the projector read or that has a row marked to read again, then prunes against the
// conversations PostgreSQL still holds. A dropped or failed offer is repaired here; an
// unchanged conversation costs its row of the heads query.
func (p *ConversationProjector) reconcileChanges(ctx context.Context, identityID string) error {
	p.write.Lock()
	started := p.writes
	p.write.Unlock()
	heads, err := p.source.ListProjectionHeads(ctx, identityID)
	if err != nil {
		return fmt.Errorf("runner: list conversation projection heads: %w", err)
	}
	live := make(map[string]struct{}, len(heads))
	var failures []error
	for _, conversationID := range slices.Sorted(maps.Keys(heads)) {
		live[conversationID] = struct{}{}
		p.write.Lock()
		replay := p.replays[conversationProjectionOffer{identityID: identityID, conversationID: conversationID}]
		p.write.Unlock()
		if heads[conversationID] <= replay.read && replay.dirtyFrom == 0 {
			continue
		}
		if err := p.projectConversation(ctx, identityID, conversationID); err != nil {
			failures = append(failures, err)
		}
	}
	// The heads name every live conversation whatever failed above, so the prune is safe.
	failures = append(failures, p.finishReconcile(ctx, identityID, live, started))
	return errors.Join(failures...)
}

func (p *ConversationProjector) finishReconcile(
	ctx context.Context, identityID string, live map[string]struct{}, started uint64,
) error {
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
