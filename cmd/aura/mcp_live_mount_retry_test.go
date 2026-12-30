package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/goleak"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

const lateOwner = "b130c94d-a213-463a-a797-ec124104363a"

func TestLateMountSchedule(t *testing.T) {
	for attempt, want := range map[int]time.Duration{
		0:   5 * time.Second,
		1:   10 * time.Second,
		2:   30 * time.Second,
		3:   time.Minute,
		4:   2 * time.Minute,
		5:   5 * time.Minute,
		6:   10 * time.Minute,
		7:   30 * time.Minute,
		8:   60 * time.Minute,
		100: 60 * time.Minute,
	} {
		if got := lateMountDelay(attempt); got != want {
			t.Errorf("lateMountDelay(%d) = %v, want %v", attempt, got, want)
		}
	}
}

// A sidecar that was down when Aura started is mounted when it comes up, with no restart:
// the loop tries on the schedule, mounts once, counts it once, and ends.
func TestLateMountMountsWhenTheServerComesUp(t *testing.T) {
	live, sidecar, clock, reader := lateMountFixture(t, 2)

	done := runRetryLate(live, "memory")
	for _, want := range []time.Duration{lateMountDelay(0), lateMountDelay(1), lateMountDelay(2)} {
		clock.advance(t, want)
	}
	waitDone(t, done, "the loop did not end after the server mounted")

	if !live.Mounted("memory") {
		t.Fatal("the server is not mounted after it came up")
	}
	if got := sidecar.counts(); got != (sidecarCounts{opens: 3}) {
		t.Fatalf("sidecar = %+v, want three opens and nothing closed", got)
	}
	if got := len(live.closers); got != 1 {
		t.Fatalf("closers = %d, want the late mount's one", got)
	}
	if got := lateMountCounts(t, reader); got != 1 {
		t.Fatalf("late_mounted = %d, want 1", got)
	}
	if err := live.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := sidecar.counts().closes; got != 1 {
		t.Fatalf("closes after Close = %d, want the late mount's session closed once", got)
	}
}

// A server the operator disables between two attempts is not tried again.
func TestLateMountStopsWhenTheServerIsDisabled(t *testing.T) {
	live, sidecar, clock, reader := lateMountFixture(t, 1_000)

	done := runRetryLate(live, "memory")
	clock.advance(t, lateMountDelay(0))
	clock.waitAsleep(t, lateMountDelay(1))
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"memory": disabled(lateServer()),
	}}))
	clock.wake(t)
	waitDone(t, done, "the loop went on after the server was disabled")

	if got := sidecar.counts().opens; got != 1 {
		t.Fatalf("opens = %d, want no attempt after the disable", got)
	}
	if got := lateMountCounts(t, reader); got != 0 {
		t.Fatalf("late_mounted = %d, want none", got)
	}
}

// An owner deprovisioned between attempts leaves no grant to mount with; OnAuthorized mounts
// the server when one appears, so the loop ends rather than spending attempts on it.
func TestLateMountStopsWhenTheOwnerIsGone(t *testing.T) {
	live, sidecar, clock, _ := lateMountFixture(t, 0)
	live.ownerContext = noGrantOwner

	done := runRetryLate(live, "memory")
	clock.advance(t, lateMountDelay(0))
	waitDone(t, done, "the loop went on with no grant owner")

	if got := sidecar.counts().opens; got != 0 {
		t.Fatalf("opens = %d, want no attempt without an owner", got)
	}
}

// An operator's mount and a late attempt leave one mount and one live closer: the operator's
// while the loop sleeps, the operator's while it is in flight and the attempt waits on the
// lock, and the operator's replacing the late session when the attempt is in flight first.
func TestLateMountAndMountNowLeaveOneMount(t *testing.T) {
	t.Run("MountNow while the retry sleeps", func(t *testing.T) {
		live, sidecar, clock, reader := lateMountFixture(t, 0)
		done := runRetryLate(live, "memory")
		clock.waitAsleep(t, lateMountDelay(0))

		live.MountNow(identityctx.WithIdentityID(t.Context(), lateOwner), "memory", lateServer())
		clock.wake(t)
		waitDone(t, done, "the loop went on after the operator's mount")

		if got := sidecar.counts(); got != (sidecarCounts{opens: 1}) {
			t.Fatalf("sidecar = %+v, want the operator's one open and no second session", got)
		}
		if got := lateMountCounts(t, reader); got != 0 {
			t.Fatalf("late_mounted = %d, want none: the operator mounted it", got)
		}
		requireOneLiveMount(t, live, sidecar)
	})

	// The operator's open is held while the late attempt reaches the server's lock, so the
	// attempt contends for it and finds the operator's mount once it gets it.
	t.Run("the attempt while MountNow is in flight", func(t *testing.T) {
		live, sidecar, clock, reader := lateMountFixture(t, 0)
		atLock := make(chan struct{})
		live.ownerContext = func(ctx context.Context, name string, server mcp.ManagedServer) (context.Context, error) {
			close(atLock)
			return ownedByLateOwner(ctx, name, server)
		}
		entered, release := sidecar.blockNextOpen()
		mounted := make(chan struct{})
		go func() {
			live.MountNow(identityctx.WithIdentityID(context.Background(), lateOwner), "memory", lateServer())
			close(mounted)
		}()
		waitDone(t, entered, "the operator's mount never opened the sidecar")
		done := runRetryLate(live, "memory")
		clock.advance(t, lateMountDelay(0))
		waitDone(t, atLock, "the late attempt never reached the server's lock")
		release()
		waitDone(t, mounted, "the operator's mount never finished")
		waitDone(t, done, "the loop went on after the operator's mount")

		if got := sidecar.counts(); got != (sidecarCounts{opens: 1}) {
			t.Fatalf("sidecar = %+v, want the operator's one open and no second session", got)
		}
		if got := lateMountCounts(t, reader); got != 0 {
			t.Fatalf("late_mounted = %d, want none: the operator mounted it", got)
		}
		requireOneLiveMount(t, live, sidecar)
	})

	// The other order: the late attempt is mid-open, and the operator's mount, which replaces
	// any earlier one, closes the late session once it gets the lock.
	t.Run("MountNow while the attempt is in flight", func(t *testing.T) {
		live, sidecar, clock, reader := lateMountFixture(t, 0)
		entered, release := sidecar.blockNextOpen()
		done := runRetryLate(live, "memory")
		clock.advance(t, lateMountDelay(0))
		waitDone(t, entered, "the late attempt never opened the sidecar")

		mounted := make(chan struct{})
		go func() {
			live.MountNow(identityctx.WithIdentityID(context.Background(), lateOwner), "memory", lateServer())
			close(mounted)
		}()
		release()
		waitDone(t, done, "the loop did not end after its attempt mounted")
		waitDone(t, mounted, "the operator's mount never finished")

		if got := sidecar.counts(); got != (sidecarCounts{opens: 2, closes: 1}) {
			t.Fatalf("sidecar = %+v, want the late session replaced by the operator's", got)
		}
		if got := lateMountCounts(t, reader); got != 1 {
			t.Fatalf("late_mounted = %d, want the late attempt's one", got)
		}
		requireOneLiveMount(t, live, sidecar)
	})
}

// A disable writes the registry, then unmounts. One that lands between the attempt's read of the
// registry and its lock finds nothing to unmount, so the attempt reads the registry again under
// the lock and stands down (final review f2).
func TestLateMountSeesADisableThatLandsBeforeItsLock(t *testing.T) {
	live, sidecar, clock, reader := lateMountFixture(t, 0)
	read, disabledNow := make(chan struct{}), make(chan struct{})
	live.ownerContext = func(ctx context.Context, name string, server mcp.ManagedServer) (context.Context, error) {
		close(read)
		<-disabledNow
		return ownedByLateOwner(ctx, name, server)
	}
	done := runRetryLate(live, "memory")
	clock.advance(t, lateMountDelay(0))
	waitDone(t, read, "the late attempt never read the registry")
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"memory": disabled(lateServer()),
	}}))
	live.Unmount("memory")
	close(disabledNow)
	waitDone(t, done, "the loop went on after the server was disabled")

	if got := sidecar.counts().opens; got != 0 {
		t.Fatalf("opens = %d, want the disabled server left unmounted", got)
	}
	if live.Mounted("memory") || lateMountCounts(t, reader) != 0 {
		t.Fatal("the disabled server was mounted late")
	}
}

// An owner lookup that fails, as while Postgres is down, is tried again at the next step; only
// an owner known to be missing ends the loop (final review p1).
func TestLateMountRetriesAFailedOwnerLookup(t *testing.T) {
	live, sidecar, clock, reader := lateMountFixture(t, 0)
	lookups := 0
	live.ownerContext = func(ctx context.Context, name string, server mcp.ManagedServer) (context.Context, error) {
		lookups++
		if lookups == 1 {
			return ctx, errors.New("list identities: dial tcp 172.18.0.3:5432: connect: connection refused")
		}
		return ownedByLateOwner(ctx, name, server)
	}
	done := runRetryLate(live, "memory")
	clock.advance(t, lateMountDelay(0))
	clock.advance(t, lateMountDelay(1))
	waitDone(t, done, "the loop did not end after the lookup recovered")

	if got := sidecar.counts().opens; got != 1 || !live.Mounted("memory") {
		t.Fatalf("opens = %d, mounted = %v: want one attempt, after the lookup recovered", got, live.Mounted("memory"))
	}
	if got := lateMountCounts(t, reader); got != 1 {
		t.Fatalf("late_mounted = %d, want 1", got)
	}
}

// Close ends an owner lookup that hangs, as on a Postgres that accepts and never answers, instead
// of waiting on it (final review p2), and does not log the lookup it cancelled as a failure (N3).
func TestLateMountCloseEndsAHungOwnerLookup(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	live, sidecar, clock, _ := lateMountFixture(t, 0)
	logs := captureLogs(t)
	inLookup := make(chan struct{})
	live.ownerContext = func(ctx context.Context, _ string, _ mcp.ManagedServer) (context.Context, error) {
		close(inLookup)
		<-ctx.Done()
		return ctx, ctx.Err()
	}
	live.scheduleLateMount(context.Background(), "memory")
	clock.advance(t, lateMountDelay(0))
	waitDone(t, inLookup, "the late attempt never looked up the owner")

	closed := make(chan struct{})
	go func() {
		_ = live.Close()
		close(closed)
	}()
	waitDone(t, closed, "Close waited on a hung owner lookup")
	if got := sidecar.counts().opens; got != 0 {
		t.Fatalf("opens = %d, want none", got)
	}
	if got := logs(); strings.Contains(got, "could not resolve the grant owner") {
		t.Fatalf("the lookup Close cancelled was logged as a failure:\n%s", got)
	}
}

// Close ends a registry read that hangs, the one the attempt makes under the server's lock
// included, instead of waiting on it with the lock held (fix-wave re-review N2).
func TestLateMountCloseEndsAHungRegistryReadUnderTheLock(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	live, sidecar, clock, _ := lateMountFixture(t, 0)
	logs := captureLogs(t)
	read := loadManagedMCPConfigContext
	t.Cleanup(func() { loadManagedMCPConfigContext = read })
	underLock := make(chan struct{})
	reads := 0
	loadManagedMCPConfigContext = func(ctx context.Context) (mcp.ManagedConfig, error) {
		if reads++; reads == 1 {
			return read(ctx)
		}
		close(underLock)
		<-ctx.Done()
		return mcp.ManagedConfig{}, ctx.Err()
	}
	live.scheduleLateMount(context.Background(), "memory")
	clock.advance(t, lateMountDelay(0))
	waitDone(t, underLock, "the late attempt never read the registry under the lock")

	closed := make(chan struct{})
	go func() {
		_ = live.Close()
		close(closed)
	}()
	waitDone(t, closed, "Close waited on a hung registry read")
	if got := sidecar.counts().opens; got != 0 {
		t.Fatalf("opens = %d, want none", got)
	}
	if got := logs(); strings.Contains(got, "could not read the MCP registry") {
		t.Fatalf("the read Close cancelled was logged as a failure:\n%s", got)
	}
}

// A boot failure and a live failure of the same server run one loop, not two.
func TestLateMountRunsOneLoopPerServer(t *testing.T) {
	live, _, clock, _ := lateMountFixture(t, 1_000)
	first := runRetryLate(live, "memory")
	clock.waitAsleep(t, lateMountDelay(0))

	waitDone(t, runRetryLate(live, "memory"), "a second loop for the same server did not stand down")

	if err := live.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	waitDone(t, first, "Close did not end the first loop")
}

// Close ends a loop asleep on the real clock at once: a 30-minute wait never holds shutdown.
func TestLateMountStopsOnClose(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	seedLateServer(t)
	live := newTestLiveMount()

	live.scheduleLateMount(context.Background(), "memory")
	eventually(t, func() bool { return lateMountRunning(live, "memory") }, "the late mount never started")

	closed := make(chan struct{})
	go func() {
		_ = live.Close()
		close(closed)
	}()
	waitDone(t, closed, "Close waited on a sleeping late mount")
	live.scheduleLateMount(context.Background(), "memory")
	if lateMountRunning(live, "memory") {
		t.Fatal("a late mount started after Close")
	}
}

// The loop belongs to the process: when the process context ends, so does a loop asleep on
// the real clock, with no Close.
func TestLateMountEndsWithTheProcess(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	seedLateServer(t)
	processCtx, endProcess := context.WithCancel(context.Background())
	live := newLiveMount(processCtx, tools.NewRegistry(), &runtimeToolHandles{}, noGrantOwner)
	t.Cleanup(func() { _ = live.Close() })

	done := runRetryLate(live, "memory")
	eventually(t, func() bool { return lateMountRunning(live, "memory") }, "the late mount never started")
	endProcess()
	waitDone(t, done, "the late mount outlived the process")
}

// The pass boot leaves behind reads the registry once and can take minutes. A connector switched off
// meanwhile, even between its owner lookup and its lock, is not mounted.
func TestDeferredMountSeesADisableDuringThePass(t *testing.T) {
	live, sidecar, _, _ := lateMountFixture(t, 0)
	live.ownerContext = func(ctx context.Context, name string, server mcp.ManagedServer) (context.Context, error) {
		seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
			"memory": disabled(lateServer()),
		}}))
		live.Unmount(name)
		return ownedByLateOwner(ctx, name, server)
	}

	live.mountDeferred(t.Context(), map[string]mcp.ManagedServer{"memory": lateServer()})

	if got := sidecar.counts().opens; got != 0 || live.Mounted("memory") || live.Mounting("memory") {
		t.Fatalf("opens = %d, mounted %v, mounting %v; want the disabled server left alone",
			got, live.Mounted("memory"), live.Mounting("memory"))
	}
}

// Before its first handshake the pass holds nothing of a server but itself: the page must still say
// that the server is starting.
func TestStartReconnectIsMountingUntilItsPassEnds(t *testing.T) {
	live, sidecar, _, _ := lateMountFixture(t, 0)
	looking, look := make(chan struct{}), make(chan struct{})
	live.ownerContext = func(ctx context.Context, name string, server mcp.ManagedServer) (context.Context, error) {
		close(looking)
		<-look
		return ownedByLateOwner(ctx, name, server)
	}
	if live.Mounting("memory") {
		t.Fatal("mounting before the pass")
	}

	live.StartReconnect(t.Context(), &pgxpool.Pool{})
	waitDone(t, looking, "the pass never looked for the owner")
	during := live.Mounting("memory")
	close(look)
	if !during {
		t.Fatal("not mounting during the pass")
	}
	eventually(t, func() bool { return live.Mounted("memory") && !live.Mounting("memory") }, "still mounting after the pass")
	requireOneLiveMount(t, live, sidecar)
}

// A module turned on again must not wait for the step of an hour an old failure had reached.
// Asked while an attempt is running, there is no sleep to end: the loop starts over after it.
func TestMountSoonDuringAnAttemptIsNotLost(t *testing.T) {
	live, sidecar, clock, _ := lateMountFixture(t, 2)
	done := runRetryLate(live, "memory")
	clock.advance(t, lateMountDelay(0))
	clock.waitAsleep(t, lateMountDelay(1))
	entered, release := sidecar.blockNextOpen()
	clock.wake(t)
	waitDone(t, entered, "the second attempt never began")

	live.mountSoon(t.Context(), "memory")
	release()
	clock.advance(t, lateMountDelay(0))
	waitDone(t, done, "the loop did not mount the server")
	if got := sidecar.counts(); got.opens != 3 || !live.Mounted("memory") {
		t.Fatalf("sidecar = %+v, mounted %v, want a third open that mounts", got, live.Mounted("memory"))
	}
}

func TestMountSoonStartsAnOldScheduleOver(t *testing.T) {
	live, sidecar, clock, _ := lateMountFixture(t, 1)
	done := runRetryLate(live, "memory")
	clock.advance(t, lateMountDelay(0))
	clock.waitAsleep(t, lateMountDelay(1))

	live.mountSoon(t.Context(), "memory")
	clock.advance(t, lateMountDelay(0))
	waitDone(t, done, "the woken loop did not mount the server")
	if got := sidecar.counts(); got.opens != 2 || !live.Mounted("memory") {
		t.Fatalf("sidecar = %+v, mounted %v, want a second open that mounts", got, live.Mounted("memory"))
	}
}
