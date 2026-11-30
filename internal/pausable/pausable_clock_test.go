package pausable

import (
	"context"
	"runtime"
	"sync"
	"testing"
	"time"
	"weak"
)

// Two operator answers in one run each push its deadlines back by their own length.
func TestSequentialHoldsAddUp(t *testing.T) {
	clock := newFakeNow()
	c := NewClock(clock.now)
	start := clock.now()
	ctx, cancel := WithDeadline(context.Background(), start.Add(time.Minute), c)
	defer cancel()

	release := Hold(ctx)
	clock.advance(10 * time.Second)
	release()
	release = Hold(ctx)
	clock.advance(20 * time.Second)
	release()
	if got := c.Held(); got != 30*time.Second {
		t.Fatalf("held = %v after a 10s and a 20s hold, want 30s", got)
	}
	if got := deadlineOf(t, ctx); !got.Equal(start.Add(90 * time.Second)) {
		t.Fatalf("deadline = start+%v, want start+1m30s", got.Sub(start))
	}
}

// endsInsideItsCheck is a parent that ends inside WithDeadline's liveness check and still reads
// live to it. Its first Err fires the AfterFunc the context registered, gives that AfterFunc's
// goroutine 20 ms to end the child and forget it on its clock, and answers nil. A slower goroutine
// only moves its end after the watch, where its forget removes the child.
type endsInsideItsCheck struct {
	context.Context
	done chan struct{}

	mu        sync.Mutex
	afterFunc func()
	checked   bool
}

func newEndsInsideItsCheck() *endsInsideItsCheck {
	return &endsInsideItsCheck{Context: context.Background(), done: make(chan struct{})}
}

func (p *endsInsideItsCheck) Done() <-chan struct{} { return p.done }

func (p *endsInsideItsCheck) AfterFunc(f func()) func() bool {
	p.mu.Lock()
	p.afterFunc = f
	p.mu.Unlock()
	return func() bool { return false }
}

func (p *endsInsideItsCheck) Err() error {
	p.mu.Lock()
	if p.checked {
		p.mu.Unlock()
		return context.Canceled
	}
	p.checked = true
	f := p.afterFunc
	p.mu.Unlock()
	f()
	time.Sleep(20 * time.Millisecond)
	return nil
}

func builtOn(parent context.Context, clock *Clock) weak.Pointer[deadlineCtx] {
	ctx, cancel := WithDeadline(parent, time.Now().Add(time.Hour), clock)
	defer cancel()
	return weak.Make(ctx.(*deadlineCtx))
}

// collectedWithin reports whether p's context is collected within two seconds, while whatever
// still ends it finishes.
func collectedWithin(p weak.Pointer[deadlineCtx]) bool {
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		runtime.GC()
		if p.Value() == nil {
			return true
		}
	}
	return false
}

// A parent that ends between WithDeadline's liveness check and the clock's watch has already
// ended the context, and its forget has run: the watch must not add the ended context to a clock
// that lives for the whole run. The run holds the clock, so no context arms a timer that could
// keep it alive.
func TestAParentEndingInsideTheLivenessCheckLeavesNothingOnTheClock(t *testing.T) {
	shared := NewClock(nil)
	run, cancelRun := WithDeadline(context.Background(), time.Now().Add(time.Hour), shared)
	defer cancelRun()
	release := Hold(run)
	defer release()
	for i := range 5 {
		if !collectedWithin(builtOn(newEndsInsideItsCheck(), shared)) {
			t.Fatalf("construction %d: the ended context is still reachable from the run's clock", i)
		}
	}
}
