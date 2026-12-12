package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
)

type fakeTidySwitch struct {
	identity string
	set      []bool
	status   MemoryTidyStatus
	err      error
}

func (f *fakeTidySwitch) Status(_ context.Context, identityID string) (MemoryTidyStatus, error) {
	f.identity = identityID
	return f.status, f.err
}

func (f *fakeTidySwitch) SetEnabled(_ context.Context, identityID string, on bool) (MemoryTidyStatus, error) {
	f.identity, f.set = identityID, append(f.set, on)
	return f.status, f.err
}

func tidyRequest(t *testing.T, service memoryTidyService, method, body string) *httptest.ResponseRecorder {
	t.Helper()
	s := NewServer(&scriptedRunner{}, nil, ServerConfig{})
	if service != nil {
		s.SetMemoryTidy(service)
	}
	req := httptest.NewRequest(method, "/api/memory-tidy", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req.WithContext(identityctx.WithIdentityID(req.Context(), "person-1")))
	return rec
}

func TestTheTidySwitchActsForThePersonSignedIn(t *testing.T) {
	next := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)
	service := &fakeTidySwitch{status: MemoryTidyStatus{Enabled: true, NextRunAt: &next, TZ: "Europe/Rome"}}
	for method, body := range map[string]string{http.MethodGet: "", http.MethodPut: `{"enabled":true}`} {
		service.identity = ""
		rec := tidyRequest(t, service, method, body)
		if rec.Code != http.StatusOK || service.identity != "person-1" {
			t.Fatalf("%s = %d for %q: %s", method, rec.Code, service.identity, rec.Body)
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got["enabled"] != true || got["next_run_at"] != "2026-12-13T02:00:00Z" || got["tz"] != "Europe/Rome" || got["last_run_failed"] != false {
			t.Errorf("%s body = %v", method, got)
		}
	}
	if len(service.set) != 1 || !service.set[0] {
		t.Errorf("set = %v, want one switch on", service.set)
	}
}

func TestTheTidySwitchRefusesABodyItDoesNotKnow(t *testing.T) {
	for _, body := range []string{``, `{}`, `{"enabled":"yes"}`, `{"enabled":true,"identity_id":"person-2"}`} {
		service := &fakeTidySwitch{}
		if rec := tidyRequest(t, service, http.MethodPut, body); rec.Code != http.StatusBadRequest || len(service.set) != 0 {
			t.Errorf("PUT %q = %d, set %v", body, rec.Code, service.set)
		}
	}
}

func TestTheTidySwitchSaysWhatItCannotDoInFixedWords(t *testing.T) {
	broken := &fakeTidySwitch{err: errors.New("dial postgres:5432 as aura")}
	for method, body := range map[string]string{http.MethodGet: "", http.MethodPut: `{"enabled":false}`} {
		if rec := tidyRequest(t, nil, method, body); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "memory_tidy_unavailable") {
			t.Errorf("%s without a service = %d %s", method, rec.Code, rec.Body)
		}
		rec := tidyRequest(t, broken, method, body)
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "memory_tidy_failed") || strings.Contains(rec.Body.String(), "postgres") {
			t.Errorf("%s with a broken store = %d %s", method, rec.Code, rec.Body)
		}
	}
}
