package passwordqueue

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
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

// A client that never sends the body it announced must not hold the only slot.
func TestAStalledBodyHoldsNoSlot(t *testing.T) {
	Size(1)
	var got atomic.Value
	srv := httptest.NewServer(Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got.Store(string(body))
	})))
	defer srv.Close()
	stalled, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stalled.Close() }()
	if _, err := fmt.Fprintf(stalled, "POST /auth/email-password/sign-in HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\n{"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/auth/email-password/sign-in", strings.NewReader(`{"email":"alex@example.com"}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("a sign-in behind a stalled body: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || got.Load() != `{"email":"alex@example.com"}` {
		t.Fatalf("status %d, body seen %q", resp.StatusCode, got.Load())
	}
}

func TestABodyPastTheLimitIsRefused(t *testing.T) {
	Size(1)
	rec := httptest.NewRecorder()
	Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the handler ran") })).
		ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/auth/email-password/sign-in", strings.NewReader(strings.Repeat("x", maxBodyBytes+1))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", rec.Code)
	}
}
