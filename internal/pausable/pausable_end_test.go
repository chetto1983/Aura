package pausable

import (
	"context"
	"errors"
	"runtime"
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

// collectedOnOneP reports whether p's context is collected once the runtime has dropped stopped
// timers. A stopped timer leaves its P's heap lazily, when that P next runs its timers, so the test
// keeps to one P and sleeps between collections: the sleep makes that P run them.
func collectedOnOneP(t *testing.T, p weak.Pointer[deadlineCtx]) bool {
	t.Helper()
	for range 20 {
		runtime.GC()
		if p.Value() == nil {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return false
}

// endedArmedCall builds a call under run on the run's clock, an hour from its deadline, optionally
// holds and releases it once so its first timer is replaced, then ends it.
func endedArmedCall(run context.Context, clock *Clock, reHold bool) weak.Pointer[deadlineCtx] {
	ctx, cancel := WithDeadline(run, time.Now().Add(time.Hour), clock)
	if reHold {
		Hold(ctx)()
	}
	cancel()
	return weak.Make(ctx.(*deadlineCtx))
}

// An ended call is not kept by the timer that would have expired it, nor by the timer a release
// replaced: a call timeout is minutes away, and a background call's ceiling longer.
func TestAnEndedCallIsNotKeptByItsTimers(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	for name, reHold := range map[string]bool{"armed once": false, "re-armed by a release": true} {
		t.Run(name, func(t *testing.T) {
			shared := NewClock(nil)
			run, cancelRun := WithDeadline(context.Background(), time.Now().Add(2*time.Hour), shared)
			defer cancelRun()
			for i := range 20 {
				if !collectedOnOneP(t, endedArmedCall(run, shared, reHold)) {
					t.Fatalf("ended call %d is still reachable", i)
				}
			}
		})
	}
}
