package agent

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
	"github.com/chetto1983/aura/internal/reasoningtrace"
	"github.com/chetto1983/aura/internal/redact"
)

const (
	streamOpenMaxAttempts       = 2
	streamOpenRetryDelay        = 750 * time.Millisecond
	streamOpenMaxRetryAfterWait = 5 * time.Second
)

func (a *LlmAgent) streamWithOpenRetry(ctx context.Context, req llm.Request, requestID string) (<-chan llm.Chunk, error) {
	if _, err := conversations.ValidateFinalRequestBudget(req, a.cfg); err != nil {
		reasoningtrace.Record("agent_request_budget_rejected", map[string]any{
			"request_id": requestID,
			"thread_id":  a.sessionID,
			"error":      err.Error(),
		})
		return nil, err
	}
	var lastErr error
	for attempt := 1; attempt <= streamOpenMaxAttempts; attempt++ {
		if a.breaker != nil {
			if err := a.breaker.Allow(); err != nil {
				return nil, err
			}
		}
		recordLLMStreamOpen()
		ch, err := a.client.Stream(ctx, req)
		if err == nil {
			if a.breaker != nil {
				a.breaker.Success()
			}
			if attempt > 1 {
				reasoningtrace.Record("agent_stream_open_retry_success", map[string]any{
					"request_id": requestID,
					"thread_id":  a.sessionID,
					"attempt":    attempt,
				})
			}
			return ch, nil
		}
		lastErr = err
		reasoningtrace.Record("agent_stream_open_error", map[string]any{
			"request_id": requestID,
			"thread_id":  a.sessionID,
			"attempt":    attempt,
			"error":      err.Error(),
		})
		if !retryableStreamOpenError(err) {
			return nil, err
		}
		if attempt == streamOpenMaxAttempts {
			// Counted only here, and in Run once a mid-stream retry is spent: the turns that
			// share a connection all fail with it, and one lost connection is not an outage.
			if a.breaker != nil {
				a.breaker.Failure(err)
			}
			return nil, err
		}
		recordLLMStreamRetry()
		timer := time.NewTimer(streamOpenRetryDelayFor(err))
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return nil, lastErr
}

// ErrContextWindowExceeded ends a run whose request no longer fits the model's window, lightened as far
// as it can be. A new run of the same work would meet it again.
var ErrContextWindowExceeded = conversations.ErrContextWindowExceeded

// IsTransientLLMError reports whether a failed model call may succeed if tried later: the rule
// the stream retry applies. A scheduled job uses it to decide whether a failure before any
// tool ran is worth a later fire (internal/cron/handlers).
func IsTransientLLMError(err error) bool {
	return retryableStreamOpenError(err)
}

func retryableStreamOpenError(err error) bool {
	// Context guard FIRST and deliberately STRICT (Pitfall 2): a deadline/cancel is
	// itself a net.Error{Timeout}, so it MUST short-circuit before the shared
	// typed-network subset (isTransientNetworkErr) can flip it to true. This is the
	// asymmetry vs the tool path, which DOES retry context.DeadlineExceeded.
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if httpErr, ok := errors.AsType[*openai_compat.HTTPError](err); ok {
		return httpErr.StatusCode == 429 || httpErr.StatusCode >= 500
	}
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		if urlErr.Timeout() {
			return true
		}
		if urlErr.Err != nil && retryableNetworkText(urlErr.Err.Error()) {
			return true
		}
	}
	if isTLSRecordCorruption(err) {
		return true
	}
	// A stream idle-timeout stall (B-08) is a retryable transport error: the stream
	// opened cleanly then went silent, so a fresh attempt may succeed.
	if errors.Is(err, openai_compat.ErrStreamIdleTimeout) {
		return true
	}
	// Typed network sentinels (net.Error timeout + io/syscall connection sentinels),
	// shared with the tool path via isTransientNetworkErr (B-13): errors.Is sees a
	// wrapped sentinel even when its rendered message carries no substring marker
	// (e.g. a platform that renders ECONNRESET as "forcibly closed"). The substring
	// table below is the last-resort fallback for platform strings without a sentinel.
	if isTransientNetworkErr(err) {
		return true
	}
	return retryableNetworkText(err.Error())
}

// badRecordMAC is TLS alert 20 (RFC 8446 §6.2): a record failed its integrity check, which a
// connection corrupted in transit produces, and a new connection is the remedy. Measured on
// the lab VM 2026-11-28: `remote error: tls: bad record MAC` on a Claude stream open ended
// the turn with no answer.
//
// It is retryable wherever it arrives, the handshake included, deliberately: a peer that
// answers a ClientHello with it is as likely a corrupted connection as a broken server, and
// the cost of being wrong is bounded by the loop (one more open, one mid-stream salvage).
const badRecordMAC tls.AlertError = 20

// isTLSRecordCorruption matches that alert whichever side raised it, at any depth: behind an
// HTTPS proxy net/http wraps it in an outer *net.OpError{Op: "proxyconnect"}. Over TCP
// crypto/tls reports an alert as a *net.OpError ("remote error" or "local error") around
// its unexported alert type (crypto/tls/conn.go); the exported tls.AlertError is what QUIC
// returns, so errors.As cannot reach it here and the alert is compared by its text.
func isTLSRecordCorruption(err error) bool {
	switch e := err.(type) {
	case nil:
		return false
	case *net.OpError:
		if (e.Op == "remote error" || e.Op == "local error") && e.Err != nil && e.Err.Error() == badRecordMAC.Error() {
			return true
		}
	case interface{ Unwrap() []error }:
		return slices.ContainsFunc(e.Unwrap(), isTLSRecordCorruption)
	}
	return isTLSRecordCorruption(errors.Unwrap(err))
}

// reportLLMError logs and counts a failed LLM call and reports whether the run's caller
// stopped it. A stop the caller asked for, a canceled error with the run's own context
// canceled, is not an LLM failure: it logs at INFO and stays out of the error metric. A
// deadline, the run's own included, is a timeout and stays an error.
func (a *LlmAgent) reportLLMError(ic InvocationContext, requestID, prefix string, err error) bool {
	kind := llmErrorKind(prefix, err)
	if errors.Is(err, context.Canceled) && errors.Is(ic.Ctx.Err(), context.Canceled) {
		slog.Info("agent llm call stopped by the caller", "request_id", redact.Line(requestID), "thread_id", redact.Line(a.sessionID), "kind", kind)
		return true
	}
	recordLLMError(kind)
	slog.Error("agent llm call error", "request_id", redact.Line(requestID), "thread_id", redact.Line(a.sessionID), "kind", kind, "err", err)
	return false
}

func llmErrorKind(prefix string, err error) string {
	switch {
	case errors.Is(err, llm.ErrBreakerOpen):
		return "breaker_open"
	case errors.Is(err, context.Canceled):
		return prefix + "_canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return prefix + "_deadline"
	case retryableStreamOpenError(err):
		return prefix + "_retryable"
	default:
		return prefix
	}
}

func retryableNetworkText(s string) bool {
	s = strings.ToLower(s)
	for _, marker := range []string{
		"wsarecv",
		"connection attempt failed",
		"connection reset",
		"connection refused",
		"connection timed out",
		"server closed idle connection",
		"unexpected eof",
		// The peer closed a kept connection while a prompt was being sent.
		"broken pipe",
		"use of closed network connection",
		// net/http exports no type for its HTTP/2 errors. These end a connection or a stream
		// that was lost; it retries "client conn not usable" and a graceful GOAWAY itself.
		"http2: client connection lost",
		"http2: client connection force closed",
		"http2: client conn is closed",
		"http2: client conn could not be established",
		"http2: server sent goaway and closed the connection",
		"; internal_error; received from peer",
		"; refused_stream; received from peer",
	} {
		if strings.Contains(s, marker) {
			return true
		}
	}
	return s == "eof"
}

func streamOpenRetryDelayFor(err error) time.Duration {
	var httpErr *openai_compat.HTTPError
	if errors.As(err, &httpErr) && httpErr.RetryAfterSec > 0 {
		d := time.Duration(httpErr.RetryAfterSec) * time.Second
		if d > streamOpenMaxRetryAfterWait {
			return streamOpenMaxRetryAfterWait
		}
		return d
	}
	return streamOpenRetryDelay
}
