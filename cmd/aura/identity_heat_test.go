package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/identity"
)

type heatClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *heatClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *heatClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

type countingLister struct {
	mu         sync.Mutex
	identities []identity.Identity
	lists      int
}

func (l *countingLister) ListIdentities(context.Context) ([]identity.Identity, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lists++
	return slices.Clone(l.identities), nil
}

func (l *countingLister) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lists
}

// workQueue answers each identity's ProcessOnce from its pending count, one job a call.
type workQueue struct {
	mu      sync.Mutex
	pending map[string]int
	calls   []string
}

func (q *workQueue) processor(identityID string) runtimeIngestionProcessor {
	return workFunc(func() int {
		q.mu.Lock()
		defer q.mu.Unlock()
		q.calls = append(q.calls, identityID)
		if q.pending[identityID] == 0 {
			return 0
		}
		q.pending[identityID]--
		return 1
	})
}

func (q *workQueue) add(identityID string, jobs int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.pending[identityID] += jobs
}

func (q *workQueue) takeCalls() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	calls := q.calls
	q.calls = nil
	slices.Sort(calls)
	return calls
}

type workFunc func() int

func (f workFunc) ProcessOnce(context.Context) (int, error) { return f(), nil }

func newHeatHarness(t *testing.T, window time.Duration, ids ...string) (*runtimeTenantIngestionProcessor, *countingLister, *workQueue, *heatClock) {
	t.Helper()
	clock := &heatClock{at: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	heat := newIdentityHeat(window)
	heat.now = clock.Now
	lister := &countingLister{}
	for _, id := range ids {
		lister.identities = append(lister.identities, identity.Identity{ID: id})
	}
	queue := &workQueue{pending: map[string]int{}}
	processor := &runtimeTenantIngestionProcessor{
		identities: lister,
		width:      1,
		heat:       heat,
		worker:     func(identityID, _ string) runtimeIngestionProcessor { return queue.processor(identityID) },
	}
	return processor, lister, queue, clock
}

func pass(t *testing.T, p *runtimeTenantIngestionProcessor) int {
	t.Helper()
	processed, err := p.ProcessOnce(t.Context())
	if err != nil {
		t.Fatalf("ProcessOnce: %v", err)
	}
	return processed
}

func TestAColdPassReadsNoIdentityUntilTheSweep(t *testing.T) {
	p, lister, queue, clock := newHeatHarness(t, 0, "a", "b")
	pass(t, p)
	if calls := queue.takeCalls(); !slices.Equal(calls, []string{"a", "b"}) || lister.count() != 1 {
		t.Fatalf("first pass read %v with %d lists, want every identity once", calls, lister.count())
	}
	for range 59 {
		clock.advance(time.Second)
		pass(t, p)
	}
	if calls := queue.takeCalls(); len(calls) != 0 || lister.count() != 1 {
		t.Fatalf("cold passes read %v with %d lists, want nothing", calls, lister.count())
	}
	clock.advance(time.Second)
	pass(t, p)
	if calls := queue.takeCalls(); !slices.Equal(calls, []string{"a", "b"}) || lister.count() != 2 {
		t.Fatalf("the sweep read %v with %d lists, want every identity again", calls, lister.count())
	}
}

func TestAWakeDrainsItsIdentityAndNoOther(t *testing.T) {
	p, lister, queue, clock := newHeatHarness(t, 0, "a", "b")
	pass(t, p)
	queue.takeCalls()
	queue.add("b", 3)
	p.heat.Wake("b")
	processed := 0
	for range 5 {
		clock.advance(time.Second)
		processed += pass(t, p)
	}
	if calls := queue.takeCalls(); processed != 3 || !slices.Equal(calls, []string{"b", "b", "b", "b"}) {
		t.Fatalf("processed %d reading %v, want 3 jobs of b then one empty read", processed, calls)
	}
	if lister.count() != 1 {
		t.Fatalf("lists = %d, want only the first sweep", lister.count())
	}
}

func TestAWakeWindowKeepsItsIdentityWarmUntilItEnds(t *testing.T) {
	p, _, queue, clock := newHeatHarness(t, 10*time.Second, "a")
	pass(t, p)
	queue.takeCalls()
	p.heat.Wake("a")
	for range 15 {
		clock.advance(time.Second)
		pass(t, p)
	}
	// The passes at 1 to 9 s fall inside the 10 s window; the one at 10 s is past it.
	if calls := queue.takeCalls(); len(calls) != 9 {
		t.Fatalf("read a %d times in 15 s, want the 9 inside its window", len(calls))
	}
}

func TestAWakeForAnIdentityTheSweepDidNotSeeSweepsAgain(t *testing.T) {
	p, lister, queue, clock := newHeatHarness(t, time.Minute, "a")
	pass(t, p)
	queue.takeCalls()
	lister.identities = append(lister.identities, identity.Identity{ID: "new"}, identity.Identity{ID: "gone", Deactivated: true})
	queue.add("new", 1)
	p.heat.Wake("new")
	p.heat.Wake("gone")
	clock.advance(time.Second)
	if processed := pass(t, p); processed != 1 || lister.count() != 2 {
		t.Fatalf("processed %d with %d lists, want the new identity's job from a second sweep", processed, lister.count())
	}
	queue.takeCalls()
	for range 3 {
		clock.advance(time.Second)
		pass(t, p)
	}
	if calls := queue.takeCalls(); !slices.Equal(calls, []string{"new", "new", "new"}) || lister.count() != 2 {
		t.Fatalf("read %v with %d lists, want only the warm new identity and no sweep for the deactivated one", calls, lister.count())
	}
}

func TestAClockSteppedBackSweeps(t *testing.T) {
	p, lister, _, clock := newHeatHarness(t, 0, "a")
	pass(t, p)
	clock.advance(-time.Hour)
	pass(t, p)
	if lister.count() != 2 {
		t.Fatalf("lists = %d, want a sweep after the clock went back", lister.count())
	}
}

func TestAProcessorWithoutHeatReadsEveryIdentityEveryPass(t *testing.T) {
	p, lister, queue, _ := newHeatHarness(t, 0, "a")
	p.heat = nil
	pass(t, p)
	pass(t, p)
	if calls := queue.takeCalls(); len(calls) != 2 || lister.count() != 2 {
		t.Fatalf("read %v with %d lists, want every pass to sweep", calls, lister.count())
	}
}

func TestTheWorkersStopTheirListener(t *testing.T) {
	started := make(chan struct{})
	workers := &runtimeProcessingWorkers{listen: func(ctx context.Context) {
		close(started)
		<-ctx.Done()
	}}
	workers.Start(t.Context())
	<-started
	done := make(chan struct{})
	go func() {
		workers.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not end the listener")
	}
}

// A sweep whose list fails keeps the warm identities and the unseen one for the next pass.
func TestAFailedSweepKeepsTheWarmIdentities(t *testing.T) {
	p, lister, queue, clock := newHeatHarness(t, 0, "a")
	pass(t, p)
	queue.takeCalls()
	queue.add("a", 2)
	p.heat.Wake("a")
	clock.advance(time.Second)
	pass(t, p)
	p.heat.Wake("new")
	p.identities = failingLister{}
	clock.advance(time.Second)
	if _, err := p.ProcessOnce(t.Context()); err == nil {
		t.Fatal("a failing list reported no error")
	}
	p.identities = lister
	lister.identities = append(lister.identities, identity.Identity{ID: "new"})
	clock.advance(time.Second)
	pass(t, p)
	queue.mu.Lock()
	left := queue.pending["a"]
	queue.mu.Unlock()
	if left != 0 {
		t.Fatalf("a has %d jobs left after the failed sweep, want them drained by the retried one", left)
	}
}

func TestAListenerStartingAgainSweeps(t *testing.T) {
	p, lister, _, clock := newHeatHarness(t, 0, "a")
	pass(t, p)
	clock.advance(time.Second)
	p.heat.resweep()
	pass(t, p)
	if lister.count() != 2 {
		t.Fatalf("lists = %d, want a sweep after the listener listened again", lister.count())
	}
}

// The listener wakes from its own goroutine while passes run; the race detector checks the heat.
func TestWakesFromAnotherGoroutineReachTheNextPasses(t *testing.T) {
	p, _, queue, _ := newHeatHarness(t, 0, "a", "b")
	p.heat.now = time.Now
	pass(t, p)
	queue.add("b", 50)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			p.heat.Wake("b")
		}
	}()
	processed := 0
	for range 200 {
		processed += pass(t, p)
		if processed == 50 {
			break
		}
	}
	<-done
	for range 60 {
		processed += pass(t, p)
	}
	if processed != 50 {
		t.Fatalf("processed %d of b's 50 jobs", processed)
	}
}

type failingLister struct{}

func (failingLister) ListIdentities(context.Context) ([]identity.Identity, error) {
	return nil, errors.New("postgres restarting")
}
