package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/passwordqueue"
)

// Every route that hashes a password or an answer waits for the password queue: with its one
// slot held, each answers busy once its request gives up.
func TestTheRoutesThatHashWaitForThePasswordQueue(t *testing.T) {
	const localID = "00000000-0000-0000-0000-000000000001"
	passwordqueue.Size(1)
	release, err := passwordqueue.Hold(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	handler, err := newServeHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("a hashing route ran past the held slot")
	}), authulaTestDeps(localID, adminIdentities{id: localID}), &fakeAuthulaProvider{}, "")
	if err != nil {
		t.Fatalf("newServeHandler: %v", err)
	}
	for _, path := range []string{
		"/api/auth/bootstrap/operator",
		"/api/auth/password-reset/start",
		"/api/auth/password-reset/question",
		"/api/auth/password-reset/verify",
		"/api/auth/password-reset/complete",
		"/api/onboarding/tok/provision",
		"/api/me/password",
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(`{}`))
		addAuthulaSession(req)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		cancel()
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("POST %s = %d, want 503 behind the held slot", path, rec.Code)
		}
	}
}
