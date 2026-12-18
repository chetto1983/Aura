package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
)

type fakeMailAlertSwitch struct {
	identities []string
	set        []bool
	status     MailAlertStatus
	err        error
}

func (f *fakeMailAlertSwitch) Status(_ context.Context, identityID string) (MailAlertStatus, error) {
	f.identities = append(f.identities, identityID)
	return f.status, f.err
}

func (f *fakeMailAlertSwitch) SetEnabled(_ context.Context, identityID string, on bool) (MailAlertStatus, error) {
	f.identities, f.set = append(f.identities, identityID), append(f.set, on)
	return f.status, f.err
}

func mailAlertRequest(t *testing.T, service mailAlertService, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	s := NewServer(&scriptedRunner{}, nil, ServerConfig{})
	if service != nil {
		s.SetMailAlert(service)
	}
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req.WithContext(identityctx.WithIdentityID(req.Context(), "person-1")))
	return rec
}

func TestMailAlertAPIActsForThePersonSignedIn(t *testing.T) {
	service := &fakeMailAlertSwitch{status: MailAlertStatus{Enabled: true, Sentence: "mail di Monica, clienti", Memory: true}}
	for method, body := range map[string]string{http.MethodGet: "", http.MethodPut: `{"enabled":true}`} {
		rec := mailAlertRequest(t, service, method, "/api/mail-alert", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", method, rec.Code, rec.Body)
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got["enabled"] != true || got["sentence"] != "mail di Monica, clienti" || got["memory"] != true || got["documents"] != false {
			t.Errorf("%s body = %v", method, got)
		}
	}
	if len(service.set) != 1 || !service.set[0] {
		t.Errorf("set = %v, want one switch on", service.set)
	}
}

// The alerts are the signed-in person's: no route takes an identity, a body naming another is
// refused before the service is asked, and a query string naming one is not read.
func TestMailAlertAPIRejectsAnotherIdentity(t *testing.T) {
	for _, body := range []string{``, `{}`, `{"enabled":"yes"}`, `{"enabled":true,"identity_id":"person-2"}`} {
		service := &fakeMailAlertSwitch{}
		if rec := mailAlertRequest(t, service, http.MethodPut, "/api/mail-alert", body); rec.Code != http.StatusBadRequest || len(service.set) != 0 {
			t.Errorf("PUT %q = %d, set %v", body, rec.Code, service.set)
		}
	}
	service := &fakeMailAlertSwitch{}
	for method, body := range map[string]string{http.MethodGet: "", http.MethodPut: `{"enabled":false}`} {
		if rec := mailAlertRequest(t, service, method, "/api/mail-alert?identity_id=person-2", body); rec.Code != http.StatusOK {
			t.Fatalf("%s = %d", method, rec.Code)
		}
	}
	if len(service.identities) != 2 || service.identities[0] != "person-1" || service.identities[1] != "person-1" {
		t.Fatalf("asked for %v, want the person signed in", service.identities)
	}
}

func TestMailAlertAPISaysWhatItCannotDoInFixedWords(t *testing.T) {
	broken := &fakeMailAlertSwitch{err: errors.New("2 accounts could not be read (gmail x1) at postgres:5432")}
	for method, body := range map[string]string{http.MethodGet: "", http.MethodPut: `{"enabled":true}`} {
		if rec := mailAlertRequest(t, nil, method, "/api/mail-alert", body); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "mail_alert_unavailable") {
			t.Errorf("%s without a service = %d %s", method, rec.Code, rec.Body)
		}
		rec := mailAlertRequest(t, broken, method, "/api/mail-alert", body)
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "mail_alert_failed") || strings.Contains(rec.Body.String(), "postgres") {
			t.Errorf("%s with a broken store = %d %s", method, rec.Code, rec.Body)
		}
	}
}
