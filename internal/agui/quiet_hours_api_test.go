package agui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/identityctx"
)

// fakeQuietHours keeps each person's window as the store would.
type fakeQuietHours struct {
	windows    map[string]cron.QuietWindow
	identities []string
	writes     int
	err        error
}

func (f *fakeQuietHours) QuietWindow(_ context.Context, identityID string) (cron.QuietWindow, bool, error) {
	f.identities = append(f.identities, identityID)
	w, ok := f.windows[identityID]
	return w, ok, f.err
}

func (f *fakeQuietHours) SetQuietWindow(_ context.Context, identityID string, w *cron.QuietWindow) error {
	f.identities, f.writes = append(f.identities, identityID), f.writes+1
	if f.err != nil {
		return f.err
	}
	if w == nil {
		delete(f.windows, identityID)
		return nil
	}
	f.windows[identityID] = *w
	return nil
}

func quietHoursRequest(t *testing.T, service quietHoursService, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	s := NewServer(&scriptedRunner{}, nil, ServerConfig{})
	if service != nil {
		s.SetQuietHours(service)
	}
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req.WithContext(identityctx.WithIdentityID(req.Context(), "person-1")))
	return rec
}

// A window set is the window read, in the same words; {} turns it off and reads back as {}.
func TestQuietHoursAPIRoundTrip(t *testing.T) {
	service := &fakeQuietHours{windows: map[string]cron.QuietWindow{}}
	steps := []struct{ method, body, want string }{
		{http.MethodGet, "", `{}`},
		{http.MethodPut, `{"start":"22:00","end":"07:00"}`, `{"start":"22:00","end":"07:00"}`},
		{http.MethodGet, "", `{"start":"22:00","end":"07:00"}`},
		{http.MethodPut, `{"start":"00:00","end":"23:59"}`, `{"start":"00:00","end":"23:59"}`},
		{http.MethodGet, "", `{"start":"00:00","end":"23:59"}`},
		{http.MethodPut, `{}`, `{}`},
		{http.MethodGet, "", `{}`},
	}
	for _, step := range steps {
		rec := quietHoursRequest(t, service, step.method, "/api/quiet-hours", step.body)
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != step.want {
			t.Fatalf("%s %s = %d %s; want %s", step.method, step.body, rec.Code, rec.Body, step.want)
		}
	}
	for _, id := range service.identities {
		if id != "person-1" {
			t.Fatalf("asked for %v, want only the person signed in", service.identities)
		}
	}
}

// What is not a window is 400 quiet_hours_invalid, and the store is never asked; a body or a query
// naming another person is not read.
func TestQuietHoursAPIRejects(t *testing.T) {
	for _, body := range []string{
		`{"start":"25:00","end":"07:00"}`, `{"start":"24:00","end":"07:00"}`, `{"start":"7","end":"08:00"}`,
		`{"start":"22:00","end":"22:00"}`, `{"start":"","end":"07:00"}`, `{"start":"","end":""}`,
		`{"start":"22:00"}`, `{"end":"07:00"}`, `{"start":22,"end":7}`, `{"start":null,"end":"07:00"}`,
		`{"start":"22:00","end":"07:00","identity_id":"person-2"}`, ``, `[]`,
	} {
		service := &fakeQuietHours{windows: map[string]cron.QuietWindow{}}
		rec := quietHoursRequest(t, service, http.MethodPut, "/api/quiet-hours", body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "quiet_hours_invalid") || service.writes != 0 {
			t.Errorf("PUT %q = %d %s, writes %d", body, rec.Code, rec.Body, service.writes)
		}
	}
	service := &fakeQuietHours{windows: map[string]cron.QuietWindow{}}
	rec := quietHoursRequest(t, service, http.MethodPut, "/api/quiet-hours?identity_id=person-2", `{"start":"22:00","end":"07:00"}`)
	if _, theirs := service.windows["person-2"]; rec.Code != http.StatusOK || theirs || len(service.windows) != 1 {
		t.Fatalf("PUT with another identity in the query = %d, windows %v", rec.Code, service.windows)
	}
}

func TestQuietHoursAPISaysWhatItCannotDoInFixedWords(t *testing.T) {
	broken := &fakeQuietHours{windows: map[string]cron.QuietWindow{}, err: errors.New("dial tcp postgres:5432: refused")}
	for method, body := range map[string]string{http.MethodGet: "", http.MethodPut: `{"start":"22:00","end":"07:00"}`} {
		if rec := quietHoursRequest(t, nil, method, "/api/quiet-hours", body); rec.Code != http.StatusServiceUnavailable ||
			!strings.Contains(rec.Body.String(), "quiet_hours_unavailable") {
			t.Errorf("%s without a store = %d %s", method, rec.Code, rec.Body)
		}
		rec := quietHoursRequest(t, broken, method, "/api/quiet-hours", body)
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "quiet_hours_failed") ||
			strings.Contains(rec.Body.String(), "postgres") {
			t.Errorf("%s with a broken store = %d %s", method, rec.Code, rec.Body)
		}
	}
}
