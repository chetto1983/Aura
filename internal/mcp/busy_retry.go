package mcp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// busyWaitBudget is how long one MCP request waits out a server's 429s in all. Relaticle counts
// its MCP limit per minute (120 calls per user, `throttle:mcp`), so a minute covers one window.
const busyWaitBudget = 60 * time.Second

// BusyError is a server that kept answering 429 past busyWaitBudget. RetryAfter is what it last
// asked for. It reaches the caller of a tool through go-sdk's %w chain (the transport wraps a
// client.Do error with ErrRejected, which also keeps the session open).
type BusyError struct {
	RetryAfter time.Duration
}

func (e *BusyError) Error() string {
	return fmt.Sprintf("mcp server busy: retry after %s", e.RetryAfter)
}

// busyRetryRoundTripper waits out a 429 and sends the request again, on every HTTP MCP session.
// A 429 is a rate limiter's refusal of a request it did not run: for the CRM this is measured
// (Laravel's throttle middleware runs before the tool, Relaticle's routes/ai.php), so resending a
// tools/call that writes cannot write twice.
type busyRetryRoundTripper struct {
	base   http.RoundTripper
	budget time.Duration
	sleep  func(ctx context.Context, d time.Duration) error
}

func (b *busyRetryRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	var waited time.Duration
	attempt := req
	for {
		resp, err := b.base.RoundTrip(attempt)
		if err != nil || resp.StatusCode != http.StatusTooManyRequests {
			return resp, err
		}
		wait := retryAfter(resp.Header.Get("Retry-After"), time.Now())
		// Closed unread: a server that sends the 429's headers and never finishes its body would
		// otherwise hold the caller with no deadline.
		_ = resp.Body.Close()
		if wait > b.budget-waited || (req.Body != nil && req.GetBody == nil) {
			return nil, &BusyError{RetryAfter: wait}
		}
		if err := b.sleep(req.Context(), wait); err != nil {
			return nil, err
		}
		waited += wait
		// RoundTrip must not mutate the request it was handed: each resend is a clone with its
		// own copy of the body.
		attempt = req.Clone(req.Context())
		if req.GetBody != nil {
			if attempt.Body, err = req.GetBody(); err != nil {
				return nil, err
			}
		}
	}
}

// retryAfter reads Retry-After in either form RFC 9110 §10.2.3 allows: seconds (Laravel's) or an
// HTTP date, counted from now. An absent, unreadable or past value waits a second.
func retryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	// Past int64, ParseInt answers ErrRange with the bound on the number's side.
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil || errors.Is(err, strconv.ErrRange) {
		// Checked before the multiplication, which wraps: a huge count would turn negative (an
		// early resend) and a huge negative one positive (a give-up).
		if seconds <= 0 {
			return time.Second
		}
		return time.Duration(min(seconds, maxRetryAfterSeconds)) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return atLeastASecond(at.Sub(now))
	}
	return time.Second
}

// maxRetryAfterSeconds is the longest Retry-After a time.Duration holds.
const maxRetryAfterSeconds = math.MaxInt64 / int64(time.Second)

func atLeastASecond(d time.Duration) time.Duration {
	return max(d, time.Second)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// withBusyRetry wraps client's transport so a 429 is waited out, outermost, so every resend goes
// through the header wrappers again.
func withBusyRetry(base *http.Client) *http.Client {
	cloned := *base
	inner := cloned.Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	cloned.Transport = &busyRetryRoundTripper{base: inner, budget: busyWaitBudget, sleep: sleepCtx}
	return &cloned
}
