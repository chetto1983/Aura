package main

import (
	"slices"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/chetto1983/aura/internal/swarm"
	"github.com/jackc/pgx/v5/pgxpool"
)

var delegationHeatLoops = []string{"delegation claim loop", "delegation resume observer", "delegation coordinator"}

// daemonWorkers builds the daemon's asset and delegation workers as serve does, on a pool that
// dials nothing until it is asked for a connection.
func daemonWorkers(t *testing.T) (assetWorkers, delegationWorkers *runtimeProcessingWorkers) {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), "postgres://aura@127.0.0.1:1/aura")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cfg := &config.Config{SwarmDelegationLeaseSec: 300, SwarmDelegationPollSec: 2}
	assetWorkers = newRuntimeAssetProcessingWorker(cfg, pool, &recordingAssetProcessor{}, 1, nil, nil, nil)
	delegationWorkers = newRuntimeDelegationWorker(&chatEnv{pool: pool, cfg: cfg}, nil, nil)
	return assetWorkers, delegationWorkers
}

// heatedLoop is one of the daemon's loops with its own heat, its identities and its work replaced
// by fakes, on a clock the test moves.
type heatedLoop struct {
	name   string
	p      *runtimeTenantIngestionProcessor
	lister *countingLister
	queue  *workQueue
}

func heatedLoops(t *testing.T, clock *heatClock, workers *runtimeProcessingWorkers, names ...string) []heatedLoop {
	t.Helper()
	var loops []heatedLoop
	for _, worker := range workers.workers {
		if !slices.Contains(names, worker.name) {
			continue
		}
		p, ok := worker.processor.(*runtimeTenantIngestionProcessor)
		if !ok || p.heat == nil {
			t.Fatalf("%s has no heat", worker.name)
		}
		p.heat.now = clock.Now
		loop := heatedLoop{
			name: worker.name, p: p,
			lister: &countingLister{identities: []identity.Identity{{ID: "a"}, {ID: "b"}}},
			queue:  &workQueue{pending: map[string]int{}},
		}
		p.identities = loop.lister
		p.worker = func(identityID, _ string) runtimeIngestionProcessor { return loop.queue.processor(identityID) }
		loops = append(loops, loop)
	}
	if len(loops) != len(names) {
		t.Fatalf("found %d of the loops %v", len(loops), names)
	}
	return loops
}

func newTestClock() *heatClock {
	return &heatClock{at: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
}

// One notification on the jobs channel wakes the asset worker and the three delegation loops that
// wait on jobs, on one listener; a notification for nobody or on another channel wakes none.
func TestOneJobNotificationWakesTheAssetWorkerAndTheDelegationLoops(t *testing.T) {
	assetWorkers, delegationWorkers := daemonWorkers(t)
	clock := newTestClock()
	loops := append(heatedLoops(t, clock, assetWorkers, "asset processing worker"),
		heatedLoops(t, clock, delegationWorkers, delegationHeatLoops...)...)
	channels, listening, wake := wakeDispatch(assetWorkers.wakes, delegationWorkers.wakes)
	if !slices.Equal(channels, []string{documents.IngestionJobsChannel}) {
		t.Fatalf("listens on %v, want the jobs channel once", channels)
	}
	for _, loop := range loops {
		pass(t, loop.p)
		loop.queue.takeCalls()
		loop.queue.add("b", 1)
	}
	wake(documents.IngestionJobsChannel, "")
	wake(objectstore.ChangesChannel, "b")
	clock.advance(time.Second)
	for _, loop := range loops {
		if processed := pass(t, loop.p); processed != 0 {
			t.Fatalf("%s processed %d with no wake for it", loop.name, processed)
		}
	}
	wake(documents.IngestionJobsChannel, "b")
	clock.advance(time.Second)
	for _, loop := range loops {
		processed := pass(t, loop.p)
		if calls := loop.queue.takeCalls(); processed != 1 || !slices.Equal(calls, []string{"b"}) || loop.lister.count() != 1 {
			t.Fatalf("%s processed %d reading %v with %d lists, want b's job alone, without a sweep",
				loop.name, processed, calls, loop.lister.count())
		}
	}
	listening()
	clock.advance(time.Second)
	for _, loop := range loops {
		pass(t, loop.p)
		if loop.lister.count() != 2 {
			t.Fatalf("%s listed %d times, want a sweep once the listener listened again", loop.name, loop.lister.count())
		}
	}
}

// Idle, the delegation loops read every identity at boot and then none until the minute sweep,
// which takes the job whose notification was lost.
func TestTheIdleDelegationLoopsReadNoIdentityAndTheSweepTakesALostWake(t *testing.T) {
	_, delegationWorkers := daemonWorkers(t)
	clock := newTestClock()
	loops := heatedLoops(t, clock, delegationWorkers, delegationHeatLoops...)
	for _, loop := range loops {
		pass(t, loop.p)
		if calls := loop.queue.takeCalls(); !slices.Equal(calls, []string{"a", "b"}) {
			t.Fatalf("%s's boot pass read %v, want every identity", loop.name, calls)
		}
		loop.queue.add("a", 1)
	}
	for range 59 {
		clock.advance(time.Second)
		for _, loop := range loops {
			pass(t, loop.p)
		}
	}
	for _, loop := range loops {
		if calls := loop.queue.takeCalls(); len(calls) != 0 || loop.lister.count() != 1 {
			t.Fatalf("%s's idle passes read %v with %d lists, want nothing", loop.name, calls, loop.lister.count())
		}
	}
	clock.advance(time.Second)
	for _, loop := range loops {
		if processed := pass(t, loop.p); processed != 1 || loop.lister.count() != 2 {
			t.Fatalf("%s's sweep processed %d with %d lists, want the lost job", loop.name, processed, loop.lister.count())
		}
	}
}

// A wake outlasts what follows it and tells nothing: a retry due its backoff after its status
// change. The coordinator needs no window: a complete fan-out whose parent is busy counts as
// work, so its identity stays warm until the parent takes it (swarm.WakeCompletedFanouts).
func TestADelegationWakeOutlastsTheWorkThatFollowsItSilently(t *testing.T) {
	_, delegationWorkers := daemonWorkers(t)
	for name, due := range map[string]time.Duration{
		"delegation claim loop": swarm.DelegationRetryBackoff,
	} {
		clock := newTestClock()
		loop := heatedLoops(t, clock, delegationWorkers, name)[0]
		var woken time.Time
		ready := false
		// The claim loop keeps each identity's worker, so the work is set before its first pass.
		loop.p.worker = func(identityID, _ string) runtimeIngestionProcessor {
			return workFunc(func() int {
				if identityID != "a" || ready || woken.IsZero() || clock.Now().Sub(woken) < due {
					return 0
				}
				ready = true
				return 1
			})
		}
		pass(t, loop.p)
		woken = clock.Now()
		loop.p.heat.Wake("a")
		processed := 0
		for range 29 {
			clock.advance(2 * time.Second)
			processed += pass(t, loop.p)
		}
		if processed != 1 || loop.lister.count() != 1 {
			t.Fatalf("%s processed %d with %d lists, want the work due %s after the wake taken before the sweep",
				name, processed, loop.lister.count(), due)
		}
	}
}

func TestNoHeatNoListener(t *testing.T) {
	if wakeListener(nil) != nil || wakeListener(nil, map[string][]*identityHeat{}) != nil {
		t.Fatal("a listener with no heat to warm was built")
	}
}
