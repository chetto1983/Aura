package mcp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// scriptedTransport answers each request with the next status in turn and records the bodies it
// was sent.
type scriptedTransport struct {
	statuses []int
	after    string
	// afters, when set, is each answer's own Retry-After.
	afters []string
	// stall leaves every 429's body unfinished: its Read blocks until the test ends.
	stall  chan struct{}
	bodies []string
}

type stalledBody struct{ done chan struct{} }

func (s stalledBody) Read([]byte) (int, error) {
	<-s.done
	return 0, io.EOF
}

func (stalledBody) Close() error { return nil }

func (s *scriptedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	s.bodies = append(s.bodies, string(body))
	status := s.statuses[len(s.bodies)-1]
	header := http.Header{}
	after := s.after
	if len(s.afters) > 0 {
		after = s.afters[len(s.bodies)-1]
	}
	if status == http.StatusTooManyRequests && after != "" {
		header.Set("Retry-After", after)
	}
	reply := io.NopCloser(strings.NewReader("{}"))
	if status == http.StatusTooManyRequests && s.stall != nil {
		reply = stalledBody{done: s.stall}
	}
	return &http.Response{StatusCode: status, Header: header, Body: reply}, nil
}

func newBusyRetry(base http.RoundTripper, slept *[]time.Duration) *busyRetryRoundTripper {
	return &busyRetryRoundTripper{base: base, budget: busyWaitBudget, sleep: func(_ context.Context, d time.Duration) error {
		*slept = append(*slept, d)
		return nil
	}}
}

func busyPost(t *testing.T, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://crm.test/mcp", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestBusyRetryWaitsOutA429AndSendsTheSameBodyAgain(t *testing.T) {
	base := &scriptedTransport{statuses: []int{429, 429, 200}, after: "7"}
	var slept []time.Duration
	resp, err := newBusyRetry(base, &slept).RoundTrip(busyPost(t, `{"method":"tools/call"}`))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("RoundTrip = %v, %v, want the third answer", resp, err)
	}
	if want := []time.Duration{7 * time.Second, 7 * time.Second}; len(slept) != 2 || slept[0] != want[0] || slept[1] != want[1] {
		t.Fatalf("slept %v, want %v", slept, want)
	}
	for i, body := range base.bodies {
		if body != `{"method":"tools/call"}` {
			t.Fatalf("attempt %d sent %q, want the same body", i+1, body)
		}
	}
}

func TestBusyRetryGivesUpPastItsBudgetWithWhatTheServerAsked(t *testing.T) {
	base := &scriptedTransport{statuses: []int{429, 429, 429}, after: "45"}
	var slept []time.Duration
	_, err := newBusyRetry(base, &slept).RoundTrip(busyPost(t, "{}"))
	var busy *BusyError
	if !errors.As(err, &busy) || busy.RetryAfter != 45*time.Second {
		t.Fatalf("err = %v, want a BusyError asking for 45s", err)
	}
	// 45 s fits a 60 s budget once; a second 45 s would pass it.
	if len(slept) != 1 || len(base.bodies) != 2 {
		t.Fatalf("slept %v over %d sends, want one wait and two sends", slept, len(base.bodies))
	}
}

func TestBusyRetryReadsAnAbsentOrMalformedRetryAfterAsOneSecond(t *testing.T) {
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	past := now.Add(-time.Minute).Format(http.TimeFormat)
	for _, value := range []string{"", "soon", "-3", "0", past} {
		if got := retryAfter(value, now); got != time.Second {
			t.Errorf("retryAfter(%q) = %s, want 1s", value, got)
		}
	}
}

func TestBusyRetryReadsAnOversizedSecondsCountWithoutWrapping(t *testing.T) {
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	for _, value := range []string{"-9223372037", "-99999999999999999999"} {
		if got := retryAfter(value, now); got != time.Second {
			t.Errorf("retryAfter(%q) = %s, want 1s", value, got)
		}
	}
	for _, value := range []string{"9223372037", "99999999999999999999"} {
		if got := retryAfter(value, now); got < 290*365*24*time.Hour {
			t.Errorf("retryAfter(%q) = %s, want the longest wait", value, got)
		}
	}
}

func TestBusyRetryWaitsUntilTheDateAServerNames(t *testing.T) {
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	if got := retryAfter(now.Add(30*time.Second).Format(http.TimeFormat), now); got != 30*time.Second {
		t.Fatalf("retryAfter(date in 30s) = %s, want 30s", got)
	}
}

func TestBusyRetryGivesUpOnAFarDateWithoutWaiting(t *testing.T) {
	// A second 429 naming a date centuries away: the wait saturates, and added to the first
	// wait it would wrap negative and pass the budget check.
	base := &scriptedTransport{statuses: []int{429, 429, 200}, afters: []string{"5", "Fri, 31 Dec 2999 23:59:59 GMT", ""}}
	var slept []time.Duration
	_, err := newBusyRetry(base, &slept).RoundTrip(busyPost(t, "{}"))
	if _, ok := errors.AsType[*BusyError](err); !ok {
		t.Fatalf("err = %v, want a BusyError", err)
	}
	if len(slept) != 1 || len(base.bodies) != 2 {
		t.Fatalf("slept %v over %d sends, want the first wait only", slept, len(base.bodies))
	}
}

func TestBusyRetryDoesNotWaitOnAnUnfinished429Body(t *testing.T) {
	stall := make(chan struct{})
	t.Cleanup(func() { close(stall) })
	base := &scriptedTransport{statuses: []int{429, 200}, after: "1", stall: stall}
	var slept []time.Duration
	done := make(chan error, 1)
	go func() {
		_, err := newBusyRetry(base, &slept).RoundTrip(busyPost(t, "{}"))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RoundTrip = %v, want the second answer", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RoundTrip is still reading a 429 body the server never finished")
	}
}

func TestBusyRetryStopsWhenTheCallerGivesUp(t *testing.T) {
	base := &scriptedTransport{statuses: []int{429, 200}, after: "5"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := busyPost(t, "{}").WithContext(ctx)
	rt := &busyRetryRoundTripper{base: base, budget: busyWaitBudget, sleep: sleepCtx}
	if _, err := rt.RoundTrip(req); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the caller's cancellation", err)
	}
	if len(base.bodies) != 1 {
		t.Fatalf("%d sends, want none after the cancellation", len(base.bodies))
	}
}

// startThrottledSDKServer is the fixture server behind Laravel's throttle as Relaticle runs it: a
// tools/call is refused with 429 while refusals remain, before the tool runs.
func startThrottledSDKServer(t *testing.T, refusals int32, after string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	srv := newSDKFixtureServer(1, 0)
	handler := sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return srv }, nil)
	var ran atomic.Int32
	left := refusals
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		if bytes.Contains(body, []byte(`"tools/call"`)) {
			if left > 0 {
				left--
				w.Header().Set("Retry-After", after)
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			ran.Add(1)
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		for session := range srv.Sessions() {
			_ = session.Close()
		}
		ts.Close()
	})
	return ts, &ran
}

func openThrottled(t *testing.T, ts *httptest.Server) *sdkmcp.ClientSession {
	t.Helper()
	server := recipeServer(ts.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	session, err := OpenSDKSession(ctx, "crm", server, EgressPolicyForManagedServer(true, server), SessionOptions{})
	if err != nil {
		t.Fatalf("OpenSDKSession: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestASessionWaitsOutAThrottledToolCallAndRunsItOnce(t *testing.T) {
	ts, ran := startThrottledSDKServer(t, 1, "1")
	session := openThrottled(t, ts)
	res, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "echo", Arguments: map[string]any{"text": "ciao"}})
	if err != nil || res.IsError {
		t.Fatalf("CallTool = %+v, %v, want the tool's answer after the wait", res, err)
	}
	if ran.Load() != 1 {
		t.Fatalf("the tool ran %d times, want once", ran.Load())
	}
}

func TestASessionNamesAServerStillBusyAndStaysOpen(t *testing.T) {
	// 61 s is past the whole budget: the client gives up at once, with what the server asked.
	ts, ran := startThrottledSDKServer(t, 1, "61")
	session := openThrottled(t, ts)
	_, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "echo", Arguments: map[string]any{"text": "ciao"}})
	var busy *BusyError
	if !errors.As(err, &busy) || busy.RetryAfter != 61*time.Second {
		t.Fatalf("CallTool err = %v, want a BusyError through go-sdk's chain", err)
	}
	// ErrRejected keeps the session usable: the next call runs.
	if _, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "echo", Arguments: map[string]any{"text": "di nuovo"}}); err != nil {
		t.Fatalf("the call after a busy one: %v", err)
	}
	if ran.Load() != 1 {
		t.Fatalf("the tool ran %d times, want once", ran.Load())
	}
}
