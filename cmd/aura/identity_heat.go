package main

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/identity"
)

// identitySweepInterval is how often a warm-only pass still reads every active identity: what
// catches a retry whose backoff ended, a lease that expired and a wake lost while the listener
// was down.
const identitySweepInterval = time.Minute

// identityHeat says which identities a per-second pass reads (prd.md §11, 2026-12-26).
// An identity is warm for the next pass when its last pass did work, and until a wake's window
// ends; every active identity is read at the first pass and then once per sweep interval.
type identityHeat struct {
	window time.Duration
	every  time.Duration
	now    func() time.Time

	mu        sync.Mutex
	until     map[string]time.Time
	again     map[string]bool
	active    map[string]bool
	lastSweep time.Time
	// interrupt ends the context untilWoken gave.
	interrupt context.CancelFunc
}

func newIdentityHeat(window time.Duration) *identityHeat {
	return &identityHeat{
		window: window,
		every:  identitySweepInterval,
		now:    time.Now,
		until:  make(map[string]time.Time),
		again:  make(map[string]bool),
	}
}

// Wake warms identityID for the next pass and, past it, for the heat's window.
func (h *identityHeat) Wake(identityID string) {
	if h == nil || identityID == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.again[identityID] = true
	if h.interrupt != nil {
		h.interrupt()
	}
	if until := h.now().Add(h.window); until.After(h.until[identityID]) {
		h.until[identityID] = until
	}
}

// untilWoken returns a context that ends at the next wake: for work that gives way to the pass that
// reads this heat. That pass's worker is its only caller.
func (h *identityHeat) untilWoken(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.interrupt = cancel
	return ctx, cancel
}

// worked keeps identityID warm for the next pass, after a pass that did work.
func (h *identityHeat) worked(identityID string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.again[identityID] = true
}

// due returns the identities the next pass reads, or sweep true when it must read every active
// identity: at the first pass, once per interval, and when a warm identity is one the last sweep
// did not see, as a new identity is.
func (h *identityHeat) due() (warm []string, sweep bool) {
	if h == nil {
		return nil, true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	if h.lastSweep.IsZero() || now.Sub(h.lastSweep) >= h.every || now.Before(h.lastSweep) {
		return nil, true
	}
	set := maps.Clone(h.again)
	for identityID, until := range h.until {
		if now.Before(until) {
			set[identityID] = true
		} else {
			delete(h.until, identityID)
		}
	}
	for identityID := range set {
		if !h.active[identityID] {
			return nil, true
		}
	}
	clear(h.again)
	return slices.Sorted(maps.Keys(set)), false
}

// resweep makes the next pass read every active identity: what a listener that has just started
// listening asks for, since the notifications sent before it were lost.
func (h *identityHeat) resweep() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lastSweep = time.Time{}
}

// swept records the active identities a sweep read, and forgets the warmth of any other. A wake
// for an identity created while the sweep read the list is forgotten too, and waits for the next
// sweep.
func (h *identityHeat) swept(active []identity.Identity) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lastSweep = h.now()
	h.active = make(map[string]bool, len(active))
	for _, item := range active {
		h.active[item.ID] = true
	}
	for identityID := range h.again {
		if !h.active[identityID] {
			delete(h.again, identityID)
		}
	}
	for identityID := range h.until {
		if !h.active[identityID] {
			delete(h.until, identityID)
		}
	}
}
