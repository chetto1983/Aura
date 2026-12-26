package passwordqueue

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNoMoreHashesRunThanTheSlots(t *testing.T) {
	Size(2)
	t.Cleanup(func() { Size(1) })
	var running, peak atomic.Int32
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		running.Add(-1)
	}))
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/auth/email-password/sign-in", nil))
			if rec.Code != http.StatusOK {
				t.Errorf("status %d, want 200", rec.Code)
			}
		})
	}
	wg.Wait()
	if got := peak.Load(); got != 2 {
		t.Fatalf("at most %d ran at once, want 2", got)
	}
}

func TestAReadIsNotQueued(t *testing.T) {
	Size(1)
	release, err := Hold(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	rec := httptest.NewRecorder()
	Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/me", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("a GET behind a held slot answered %d", rec.Code)
	}
}

func TestARequestThatGivesUpWaitingIsAnsweredBusy(t *testing.T) {
	Size(1)
	release, err := Hold(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	rec := httptest.NewRecorder()
	Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })).
		ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/auth/email-password/sign-in", nil).WithContext(ctx))
	if called || rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("called=%v status=%d, want the handler skipped and 503 with Retry-After", called, rec.Code)
	}
}

func TestSizeKeepsAtLeastOneSlot(t *testing.T) {
	Size(0)
	t.Cleanup(func() { Size(1) })
	if Slots() != 1 {
		t.Fatalf("Slots() = %d after Size(0), want 1", Slots())
	}
}

func TestAcquireWaitsForTheSlot(t *testing.T) {
	Size(1)
	release := Acquire()
	got := make(chan struct{})
	go func() {
		defer Acquire()()
		close(got)
	}()
	select {
	case <-got:
		t.Fatal("a second Acquire ran while the only slot was held")
	case <-time.After(20 * time.Millisecond):
	}
	release()
	<-got
}
