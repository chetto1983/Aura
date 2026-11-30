package pausable

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
	"weak"
)

func waitDone(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal(what)
	}
}

func TestADeadlineThatHasArrivedEndsTheContextAtOnce(t *testing.T) {
	clock := newFakeNow()
	ctx, cancel := WithDeadline(context.Background(), clock.now(), NewClock(clock.now))
	defer cancel()
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("err = %v on a deadline equal to now, want DeadlineExceeded as context.WithDeadline gives", ctx.Err())
	}
}

// A Budget built without its clock reaches WithDeadline with nil: the context gets a clock of its
// own and keeps its deadline.
func TestANilClockGetsItsOwn(t *testing.T) {
	deadline := time.Now().Add(time.Hour)
	ctx, cancel := WithDeadline(context.Background(), deadline, nil)
	defer cancel()
	if got := deadlineOf(t, ctx); !got.Equal(deadline) {
		t.Fatalf("deadline = %v, want %v", got, deadline)
	}
	Hold(ctx)()
	if err := ctx.Err(); err != nil {
		t.Fatalf("a context on its own clock ended an hour early: %v", err)
	}
}

func TestADeadlineOneTickAwayEndsWhenTheTickPasses(t *testing.T) {
	clock := newFakeNow()
	ctx, cancel := WithDeadline(context.Background(), clock.now().Add(time.Nanosecond), NewClock(clock.now))
	defer cancel()
	if err := ctx.Err(); err != nil {
		t.Fatalf("ended a nanosecond before its deadline: %v", err)
	}
	clock.advance(time.Nanosecond)
	waitDone(t, ctx.Done(), "the deadline never fired once its tick passed")
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", ctx.Err())
	}
}

func TestALaterParentDeadlineLeavesTheOwnOne(t *testing.T) {
	parent, cancelParent := context.WithTimeout(context.Background(), time.Hour)
	defer cancelParent()
	before := time.Now()
	ctx, cancel := WithTimeout(parent, time.Minute)
	defer cancel()

	parentDeadline, _ := parent.Deadline()
	got := deadlineOf(t, ctx)
	if !got.Before(parentDeadline) || got.Before(before.Add(time.Minute)) {
		t.Fatalf("deadline = %v, want its own minute, not the parent's hour at %v", got, parentDeadline)
	}
}

// A tool call blocks on Done taken before the run is stopped, and the standard contexts below it
// register before the stop too: the parent's cancel must reach both without another read.
func TestTheParentsCancelReachesAWaiterAndAStandardChild(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	ctx, cancel := WithTimeout(parent, time.Hour)
	defer cancel()
	done := ctx.Done()
	child, cancelChild := context.WithCancel(ctx)
	defer cancelChild()

	cancelParent()
	waitDone(t, done, "a waiter on Done never saw the parent's cancel")
	waitDone(t, child.Done(), "a standard child never saw the parent's cancel")
	if !errors.Is(child.Err(), context.Canceled) {
		t.Fatalf("child err = %v, want Canceled", child.Err())
	}
}

// A dispatcher selects on Done right after a Stop, before anything reads Err.
func TestDoneShowsTheParentsCancelAtOnce(t *testing.T) {
	for range 200 {
		parent, cancelParent := context.WithCancel(context.Background())
		ctx, cancel := WithTimeout(parent, time.Hour)
		cancelParent()
		select {
		case <-ctx.Done():
		default:
			t.Fatal("Done is still open right after the parent's cancel")
		}
		cancel()
	}
}

func TestADoneParentsErrorWinsOverAPassedDeadline(t *testing.T) {
	clock := newFakeNow()
	parent, cancelParent := context.WithCancel(context.Background())
	cancelParent()
	ctx, cancel := WithDeadline(parent, clock.now().Add(-time.Second), NewClock(clock.now))
	defer cancel()
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("err = %v, want the parent's Canceled, as context.WithDeadline gives", ctx.Err())
	}
}

// The method the context package looks for when a standard child or context.AfterFunc
// registers on a context it does not know.
type afterFuncer interface {
	AfterFunc(func()) func() bool
}

func TestALateAfterFuncLeavesTheContextReadable(t *testing.T) {
	ctx, cancel := WithTimeout(context.Background(), time.Hour)
	cancel()
	ran := make(chan struct{})
	ctx.(afterFuncer).AfterFunc(func() { close(ran) })
	waitDone(t, ran, "an AfterFunc registered after the end never ran")

	read := make(chan error, 1)
	go func() { read <- ctx.Err() }()
	select {
	case err := <-read:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Err blocked after an AfterFunc registered on the ended context")
	}
}

// endedCall builds a call's context under run on the run's clock and ends it, keeping only a
// weak pointer to it.
func endedCall(run context.Context, clock *Clock, deadline time.Time) weak.Pointer[deadlineCtx] {
	ctx, cancel := WithDeadline(run, deadline, clock)
	cancel()
	return weak.Make(ctx.(*deadlineCtx))
}

// A run's context and clock outlive every tool call under them, and an ended call must not stay
// reachable from either. The clock is held, so no call arms a timer that could keep it alive.
func TestAnEndedCallIsNotKeptByItsRunOrItsClock(t *testing.T) {
	clock := newFakeNow()
	shared := NewClock(clock.now)
	run, cancelRun := WithDeadline(context.Background(), clock.now().Add(time.Hour), shared)
	defer cancelRun()
	release := Hold(run)
	defer release()

	call := endedCall(run, shared, clock.now().Add(time.Minute))
	for range 10 {
		runtime.GC()
		if call.Value() == nil {
			return
		}
	}
	t.Fatal("an ended call's context is still reachable from its run or its clock")
}

// countingNow is a frozen fake time source that counts its reads.
type countingNow struct {
	fake  *fakeNow
	reads atomic.Int64
}

func (c *countingNow) now() time.Time {
	c.reads.Add(1)
	return c.fake.now()
}

// readsAfterTheEnd builds a call on its own counting clock, deadline away, optionally holds and
// releases it once, ends it, and returns how often the clock was read during settle after the end.
// ok is false when the host stalled long enough for the call's timer to fire before its end, which
// would put a read in flight across the snapshot.
func readsAfterTheEnd(reHold bool, deadline, settle time.Duration) (reads int64, ok bool) {
	start := time.Now()
	source := &countingNow{fake: newFakeNow()}
	ctx, cancel := WithDeadline(context.Background(), source.fake.now().Add(deadline), NewClock(source.now))
	if reHold {
		Hold(ctx)()
	}
	cancel()
	ended := source.reads.Load()
	if time.Since(start) >= deadline {
		return 0, false
	}
	time.Sleep(settle)
	return source.reads.Load() - ended, true
}

// An ended call leaves no live timer behind, neither the one that would have expired it nor one a
// release replaced: a live timer keeps the context reachable until it fires, minutes later for a
// call timeout. Firing reads the call's own clock, which nothing else in the binary reads, so the
// count is independent of every other timer in the process.
func TestAnEndedCallLeavesNoTimerBehind(t *testing.T) {
	for name, reHold := range map[string]bool{"armed once": false, "re-armed by a release": true} {
		t.Run(name, func(t *testing.T) {
			for range 5 {
				reads, ok := readsAfterTheEnd(reHold, 50*time.Millisecond, 150*time.Millisecond)
				if !ok {
					continue
				}
				if reads != 0 {
					t.Fatalf("the ended call's clock was read %d times after its end: a timer outlived it", reads)
				}
				return
			}
			t.Fatal("the host stalled past the call's deadline in every attempt")
		})
	}
}
