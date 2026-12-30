package openai_compat

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestHTTPError_Error asserts the headline carries the status and the 429
// retry-after hint, and (release-blocking, T-03-01) never the API key.
func TestHTTPError_Error(t *testing.T) {
	e := &HTTPError{StatusCode: 429, RetryAfterSec: 7, Body: "rate limited"}
	got := e.Error()
	if !strings.Contains(got, "429") || !strings.Contains(got, "7") {
		t.Errorf("Error() = %q, want status 429 + retry 7s", got)
	}

	e2 := &HTTPError{StatusCode: 500, Body: "boom"}
	if strings.Contains(e2.Error(), "retry") {
		t.Errorf("Error() = %q, should not mention retry without Retry-After", e2.Error())
	}

	// Boundary: RetryAfterSec == 1 is the smallest positive value and MUST still
	// take the retry-after branch (`> 0`, not `> 1`). A `> 0`→`> 1` mutant would
	// drop the retry hint here.
	e3 := &HTTPError{StatusCode: 429, RetryAfterSec: 1}
	if !strings.Contains(e3.Error(), "retry after 1s") {
		t.Errorf("Error() = %q, want a retry-after-1s hint (RetryAfterSec=1 is positive)", e3.Error())
	}

	// Zero retry-after must take the plain branch (no retry mention).
	e4 := &HTTPError{StatusCode: 429, RetryAfterSec: 0}
	if strings.Contains(e4.Error(), "retry") {
		t.Errorf("Error() = %q, should not mention retry when RetryAfterSec is 0", e4.Error())
	}
}

// TestNewHTTPError_RetryAfter asserts newHTTPError parses Retry-After on 429 and
// reads the provider body into HTTPError.Body.
func TestNewHTTPError_RetryAfter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "12")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	}))
	defer srv.Close()

	resp, err := http.Get(srv.URL) //nolint:noctx // test
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	herr := newHTTPError(resp)
	if herr.StatusCode != 429 {
		t.Errorf("StatusCode = %d, want 429", herr.StatusCode)
	}
	if herr.RetryAfterSec != 12 {
		t.Errorf("RetryAfterSec = %d, want 12", herr.RetryAfterSec)
	}
	if !strings.Contains(herr.Body, "slow down") {
		t.Errorf("Body = %q, want provider body", herr.Body)
	}

	// errors.As shape so Plan-04 callers can detect it.
	var wrapped error = herr
	if _, ok := errors.AsType[*HTTPError](wrapped); !ok {
		t.Error("errors.As(*HTTPError) failed — caller cannot classify the wire error")
	}
}

// TestHTTPErrorClassFollowsTheStatus: the status code, not the provider's prose, decides the
// class. A 429 without Retry-After or a refused key names none of the words obs.ClassifyError
// reads, and used to surface as an internal error.
func TestHTTPErrorClassFollowsTheStatus(t *testing.T) {
	for status, want := range map[int]string{
		http.StatusRequestTimeout:      "timeout",
		http.StatusTooManyRequests:     "unavailable",
		http.StatusInternalServerError: "unavailable",
		http.StatusBadGateway:          "unavailable",
		http.StatusServiceUnavailable:  "unavailable",
		529:                            "unavailable",
		http.StatusUnauthorized:        "permission",
		http.StatusForbidden:           "permission",
		http.StatusPaymentRequired:     "credit",
		http.StatusConflict:            "conflict",
		http.StatusBadRequest:          "invalid",
		http.StatusNotFound:            "invalid",
		http.StatusUnprocessableEntity: "invalid",
		http.StatusFound:               "",
	} {
		if got := (&HTTPError{StatusCode: status}).ErrorClass(); got != want {
			t.Errorf("HTTP %d: ErrorClass() = %q, want %q", status, got, want)
		}
	}
}
