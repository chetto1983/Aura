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

// A Budget built without its clock reaches WithDeadline with nil: the context still runs down,
// and a hold still stops it.
func TestANilClockGetsItsOwn(t *testing.T) {
	ctx, cancel := WithDeadline(context.Background(), time.Now().Add(50*time.Millisecond), nil)
	defer cancel()
	release := Hold(ctx)
	time.Sleep(80 * time.Millisecond)
	if err := ctx.Err(); err != nil {
		t.Fatalf("a held context on its own clock ended: %v", err)
	}
	release()
	waitDone(t, ctx.Done(), "a context on its own clock never fired after the release")
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", ctx.Err())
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
