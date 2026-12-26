package ingestsupervisor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/objectstore"
)

// fakeChanges is a change source whose positions a test sets, and whose Listen hands the
// wake function to the test through wakes.
type fakeChanges struct {
	mu    sync.Mutex
	seq   map[string]int64
	err   error
	wakes chan func(string)
}

func (f *fakeChanges) MaxSeq(_ context.Context, identityID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	return f.seq[identityID], nil
}

func (f *fakeChanges) set(identityID string, seq int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.seq == nil {
		f.seq = make(map[string]int64)
	}
	f.seq[identityID] = seq
}

func (f *fakeChanges) Listen(ctx context.Context, wake func(string)) error {
	if f.wakes != nil {
		f.wakes <- wake
	}
	<-ctx.Done()
	return ctx.Err()
}

type fakeClock struct{ at time.Time }

func (c *fakeClock) now() time.Time { return c.at }

func newTestSupervisor(
	t *testing.T, lister IdentityLister, resolver CredentialResolver, routes RouteSource, launcher Launcher,
	options Options,
) *Supervisor {
	t.Helper()
	s := New(lister, resolver, routes, &fakeChanges{}, launcher, options)
	stopRunsAtCleanup(t, s)
	return s
}

// stopRunsAtCleanup ends the runs a test left going, as Run's shutdown does, so no result
// goroutine outlives the test.
func stopRunsAtCleanup(t *testing.T, s *Supervisor) {
	t.Cleanup(func() {
		if err := s.stopAll(context.Background()); err != nil {
			t.Errorf("stop runs: %v", err)
		}
	})
}

// poolUnderTest is a supervisor driven by hand: Reconcile and finish run on the test's
// goroutine, as Run's loop runs them.
type poolUnderTest struct {
	t        *testing.T
	s        *Supervisor
	launcher *fakeLauncher
	changes  *fakeChanges
	lister   *fakeLister
	clock    *fakeClock
	ids      []string
	logs     *bytes.Buffer
}

func newPool(t *testing.T, identities, workers int) *poolUnderTest {
	t.Helper()
	lister := &fakeLister{}
	resolver := &fakeResolver{credentials: map[string]objectstore.Credentials{}}
	var ids []string
	for i := range identities {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1)
		ids = append(ids, id)
		lister.items = append(lister.items, identity.Identity{ID: id, Kind: "user"})
		resolver.credentials[id] = objectstore.Credentials{Bucket: "aura-" + id, AccessKey: "k", SecretKey: "s"}
	}
	launcher, changes := &fakeLauncher{}, &fakeChanges{}
	logs := &bytes.Buffer{}
	clock := &fakeClock{at: time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)}
	s := New(lister, resolver, &fakeRoutes{route: testRoute}, changes, launcher, Options{
		PollInterval: 15 * time.Second, StateRoot: t.TempDir(), Workers: workers, FullPass: 30 * time.Minute,
		Logger: slog.New(slog.NewTextHandler(logs, nil)),
	})
	s.now = clock.now
	stopRunsAtCleanup(t, s)
	return &poolUnderTest{t: t, s: s, launcher: launcher, changes: changes, lister: lister, clock: clock, ids: ids, logs: logs}
}

func (p *poolUnderTest) reconcile() {
	p.t.Helper()
	if err := p.s.Reconcile(p.t.Context()); err != nil {
		p.t.Fatalf("Reconcile: %v", err)
	}
}

// complete ends the i-th run started with err, and hands its result to the supervisor.
func (p *poolUnderTest) complete(i int, err error) {
	p.t.Helper()
	p.launcher.processes[i].done <- err
	p.receive()
}

func (p *poolUnderTest) receive() {
	p.t.Helper()
	select {
	case result := <-p.s.results:
		p.s.finish(result)
		p.s.dispatch(p.t.Context())
	case <-time.After(5 * time.Second):
		p.t.Fatal("no run result within 5 s")
	}
}

func (p *poolUnderTest) starts() int { return len(p.launcher.specs) }

func (p *poolUnderTest) runningNow() int {
	n := 0
	for _, state := range p.s.identities {
		if state.run != nil {
			n++
		}
	}
	return n
}

func TestPoolRunsAtMostWorkersAtOnceAndEveryIdentityOnce(t *testing.T) {
	p := newPool(t, 5, 2)
	p.reconcile()
	if p.starts() != 2 || p.runningNow() != 2 {
		t.Fatalf("starts = %d, running = %d, want 2 of 5 with 2 workers", p.starts(), p.runningNow())
	}
	for i := 0; p.starts() < 5 || p.runningNow() > 0; i++ {
		p.complete(i, nil)
		if p.runningNow() > 2 {
			t.Fatalf("running = %d after run %d, want at most 2", p.runningNow(), i)
		}
	}
	seen := map[string]int{}
	for _, spec := range p.launcher.specs {
		seen[spec.IdentityID]++
	}
	if len(seen) != 5 || p.starts() != 5 {
		t.Fatalf("runs per identity = %v, want each of 5 exactly once", seen)
	}
	p.reconcile()
	if p.starts() != 5 {
		t.Fatalf("starts = %d after a quiet tick, want no run with nothing to do", p.starts())
	}
}

func TestPoolNeverRunsOneIdentityTwiceAndCoalescesWakes(t *testing.T) {
	p := newPool(t, 1, 4)
	id := p.ids[0]
	p.reconcile()
	p.changes.set(id, 3)
	p.s.wake(id)
	p.s.wake(id)
	p.reconcile()
	p.s.dispatch(t.Context())
	if p.starts() != 1 {
		t.Fatalf("starts = %d while the identity runs, want 1", p.starts())
	}
	p.complete(0, nil)
	if p.starts() != 2 {
		t.Fatalf("starts = %d after the run, want exactly one more for the wakes and the row", p.starts())
	}
	p.complete(1, nil)
	p.reconcile()
	if p.starts() != 2 {
		t.Fatalf("starts = %d, want none once the rows are covered", p.starts())
	}
}

func TestPoolCoversThePositionReadBeforeTheLaunch(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.changes.set(id, 5)
	p.reconcile()
	// A row commits while the run lists the bucket: the run may not have seen it.
	p.changes.set(id, 7)
	p.complete(0, nil)
	if got := p.s.identities[id].covered; got != 5 {
		t.Fatalf("covered = %d, want 5, the position read before the launch", got)
	}
	p.reconcile()
	if p.starts() != 2 {
		t.Fatalf("starts = %d, want a second run for seq 7", p.starts())
	}
	p.complete(1, nil)
	if got := p.s.identities[id].covered; got != 7 {
		t.Fatalf("covered = %d after the second run, want 7", got)
	}
}

func TestPoolRetriesAFailedRunAfterTheBackoffWithoutHoldingOthers(t *testing.T) {
	p := newPool(t, 2, 1)
	p.reconcile()
	failed := p.launcher.specs[0].IdentityID
	p.complete(0, errors.New("exit status 1"))
	if p.starts() != 2 || p.launcher.specs[1].IdentityID == failed {
		t.Fatalf("starts = %d, want the other identity run next", p.starts())
	}
	p.complete(1, nil)
	p.reconcile()
	if p.starts() != 2 {
		t.Fatal("a failed identity ran again before its backoff")
	}
	if got := p.s.identities[failed].covered; got != 0 || !p.s.identities[failed].lastFull.IsZero() {
		t.Fatalf("a failed run moved the position to %d", got)
	}
	p.clock.at = p.clock.at.Add(retryTicks * 15 * time.Second)
	p.reconcile()
	if p.starts() != 3 || p.launcher.specs[2].IdentityID != failed {
		t.Fatalf("starts = %d, want the failed identity again after the backoff", p.starts())
	}
	if !strings.Contains(p.logs.String(), "identity ingest run failed") {
		t.Fatalf("the failure was not logged: %q", p.logs.String())
	}
}

// A file that always fails extraction makes every run exit 1: the identity's next uploads must
// still be searchable at once, not after the backoff (review of 2026-12-26).
func TestPoolRunsAFailedIdentityAtOnceForANewChangeANotificationOrASpec(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.reconcile()
	p.complete(0, errors.New("exit status 1"))
	p.reconcile()
	if p.starts() != 1 {
		t.Fatal("a failed identity with nothing new ran again before its backoff")
	}
	p.changes.set(id, 1)
	p.reconcile()
	if p.starts() != 2 {
		t.Fatal("a change recorded after the failed run waited for the backoff")
	}
	p.complete(1, errors.New("exit status 1"))
	p.reconcile()
	if p.starts() != 2 {
		t.Fatal("the change the failed run already saw ran it again before the backoff")
	}
	p.s.wake(id)
	p.s.dispatch(p.t.Context())
	if p.starts() != 3 {
		t.Fatal("a notification after the failed run waited for the backoff")
	}
	p.complete(2, errors.New("exit status 1"))
	p.s.routes.(*fakeRoutes).route.Space = "es1-fedcba9876543210"
	p.reconcile()
	if p.starts() != 4 || p.launcher.specs[3].Embed.Space != "es1-fedcba9876543210" {
		t.Fatalf("starts = %d, want a new spec run at once after a failed run", p.starts())
	}
	if got := p.s.identities[id].covered; got != 0 {
		t.Fatalf("failed runs moved the position to %d", got)
	}
}

func TestPoolStopsTheRunOfARemovedIdentityAndFreesItsWorker(t *testing.T) {
	p := newPool(t, 2, 1)
	p.reconcile()
	removed := p.launcher.specs[0].IdentityID
	for i, item := range p.lister.items {
		if item.ID == removed {
			p.lister.items = append(p.lister.items[:i], p.lister.items[i+1:]...)
		}
	}
	p.reconcile()
	if !p.launcher.processes[0].stopped {
		t.Fatal("the run of a removed identity was not stopped")
	}
	p.receive()
	if p.starts() != 2 || p.launcher.specs[1].IdentityID == removed {
		t.Fatalf("starts = %d, want the remaining identity on the freed worker", p.starts())
	}
	if _, kept := p.s.identities[removed]; kept {
		t.Fatal("a removed identity kept its state")
	}
}

func TestPoolRunsEveryoneAgainOnARouteChangeWithoutStoppingRuns(t *testing.T) {
	p := newPool(t, 2, 2)
	p.reconcile()
	p.complete(0, nil)
	routes := p.s.routes.(*fakeRoutes)
	routes.route.Space = "es1-fedcba9876543210"
	p.reconcile()
	if p.launcher.processes[1].stopped {
		t.Fatal("a run in progress was stopped by the route change: it ends on its own")
	}
	if p.starts() != 3 || p.launcher.specs[2].Embed.Space != "es1-fedcba9876543210" {
		t.Fatalf("starts = %d, want the finished identity run again on the new route", p.starts())
	}
	p.complete(1, nil)
	if p.starts() != 4 || p.launcher.specs[3].Embed.Space != "es1-fedcba9876543210" {
		t.Fatalf("starts = %d, want the other identity on the new route once its run ended", p.starts())
	}
}

func TestPoolRunsAgainWhenTheFullPassIsDue(t *testing.T) {
	p := newPool(t, 1, 1)
	p.reconcile()
	p.complete(0, nil)
	p.clock.at = p.clock.at.Add(29 * time.Minute)
	p.reconcile()
	if p.starts() != 1 {
		t.Fatal("an identity ran before its full pass was due")
	}
	p.clock.at = p.clock.at.Add(time.Minute)
	p.reconcile()
	if p.starts() != 2 {
		t.Fatal("an identity did not run when its full pass was due")
	}
}

func TestPoolLaunchesNothingWhileThePositionCannotBeRead(t *testing.T) {
	p := newPool(t, 1, 1)
	p.changes.err = errors.New("connection refused")
	p.reconcile()
	p.reconcile()
	if p.starts() != 0 {
		t.Fatal("a run started without the position it covers")
	}
	if got := strings.Count(p.logs.String(), "identity change position unread"); got != 1 {
		t.Fatalf("warnings = %d, want one per change of failure", got)
	}
	p.changes.err = nil
	p.reconcile()
	if p.starts() != 1 {
		t.Fatal("no run once the position could be read")
	}
}

func TestPoolHoldsAnIdentityWhoseRunDidNotStart(t *testing.T) {
	p := newPool(t, 1, 1)
	p.launcher.err = errors.New("exec: python: not found")
	p.reconcile()
	p.launcher.err = nil
	p.reconcile()
	if p.starts() != 0 || p.s.running != 0 {
		t.Fatalf("starts = %d, running = %d, want the identity held for its backoff", p.starts(), p.s.running)
	}
	p.clock.at = p.clock.at.Add(retryTicks * 15 * time.Second)
	p.reconcile()
	if p.starts() != 1 {
		t.Fatal("the identity did not run after its backoff")
	}
}

func TestRunStartsOnANotificationAndStopsRunsOnShutdown(t *testing.T) {
	lister, resolver, ids := twoProvisionedUsers()
	lister.items = lister.items[:1]
	launcher := &fakeLauncher{started: make(chan *fakeProcess, 4)}
	changes := &fakeChanges{wakes: make(chan func(string), 1)}
	supervisor := New(lister, resolver, &fakeRoutes{route: testRoute}, changes, launcher,
		Options{PollInterval: time.Hour, StateRoot: t.TempDir(), Workers: 1})
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() { stopped <- supervisor.Run(ctx) }()

	first := waitStarted(t, launcher)
	wake := <-changes.wakes
	first.done <- nil
	changes.set(ids[0], 1)
	// The tick is an hour away: only the notification can start the second run.
	wake(ids[0])
	second := waitStarted(t, launcher)
	cancel()
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after shutdown")
	}
	launcher.mu.Lock()
	defer launcher.mu.Unlock()
	if !second.stopped {
		t.Fatal("shutdown left a run going")
	}
}

func waitStarted(t *testing.T, launcher *fakeLauncher) *fakeProcess {
	t.Helper()
	select {
	case process := <-launcher.started:
		return process
	case <-time.After(5 * time.Second):
		t.Fatal("no run started within 5 s")
		return nil
	}
}
