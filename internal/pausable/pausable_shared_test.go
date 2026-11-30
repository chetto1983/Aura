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

// releasing holds and releases a context on clock in a loop until the test ends, the way the
// elicitations of one run's calls do on the run's shared clock. Every release re-arms every context
// the clock watches.
func releasing(t *testing.T, clock *Clock) {
	t.Helper()
	other, cancelOther := WithDeadline(context.Background(), time.Now().Add(time.Hour), clock)
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			Hold(other)()
		}
	}()
	t.Cleanup(func() {
		stop.Store(true)
		<-done
		cancelOther()
	})
}

// A context built on a done parent with its deadline already past ends with the parent's error,
// even while another context's release on the shared clock re-arms what the clock watches.
func TestADoneParentsErrorWinsOverAConcurrentRelease(t *testing.T) {
	shared := NewClock(nil)
	releasing(t, shared)
	parent, cancelParent := context.WithCancel(context.Background())
	cancelParent()
	for i := range 20000 {
		ctx, cancel := WithDeadline(parent, time.Now().Add(-time.Second), shared)
		err := ctx.Err()
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("construction %d: err = %v, want the parent's Canceled", i, err)
		}
	}
}

// A context that expires while another context's release re-arms the shared clock still detaches
// from its live parent: the parent must not keep it.
func TestAnExpiryDuringAConcurrentReleaseLeavesNothingOnTheParent(t *testing.T) {
	shared := NewClock(nil)
	releasing(t, shared)
	parent := t.Context()
	const n = 20000
	ended := make([]weak.Pointer[deadlineCtx], 0, n)
	for range n {
		ctx, cancel := WithDeadline(parent, time.Now().Add(-time.Second), shared)
		cancel()
		ended = append(ended, weak.Make(ctx.(*deadlineCtx)))
	}
	for range 5 {
		runtime.GC()
	}
	for i, p := range ended {
		if p.Value() != nil {
			t.Fatalf("ended context %d of %d is still reachable from its live parent", i, n)
		}
	}
	runtime.KeepAlive(parent)
}

// Hold walks every pausable context above the call, and a run and its call often share one clock:
// that clock is held once for each, and must run again after the one release.
func TestAClockSharedByARunAndItsCallRunsAgainAfterTheRelease(t *testing.T) {
	now := newFakeNow()
	shared := NewClock(now.now)
	run, cancelRun := WithDeadline(context.Background(), now.now().Add(time.Hour), shared)
	defer cancelRun()
	call, cancelCall := WithDeadline(run, now.now().Add(time.Second), shared)
	defer cancelCall()

	release := Hold(call)
	now.advance(time.Minute)
	release()
	release()
	if got := shared.Held(); got != time.Minute {
		t.Fatalf("held = %v, want the minute counted once", got)
	}
	if err := call.Err(); err != nil {
		t.Fatalf("the call expired during the hold: %v", err)
	}
	now.advance(2 * time.Second)
	Hold(call)()
	if !errors.Is(call.Err(), context.DeadlineExceeded) {
		t.Fatalf("err = %v two seconds past the pushed-back deadline, want DeadlineExceeded", call.Err())
	}
	if err := run.Err(); err != nil {
		t.Fatalf("run err = %v, want the run still live", err)
	}
}
