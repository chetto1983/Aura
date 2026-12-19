package agui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/identityctx"
)

type fakeMailAlertSwitch struct {
	identities []string
	changes    []MailAlertChange
	status     MailAlertStatus
	err        error
}

func (f *fakeMailAlertSwitch) Apply(_ context.Context, identityID string, change MailAlertChange) (MailAlertStatus, error) {
	f.identities, f.changes = append(f.identities, identityID), append(f.changes, change)
	return f.status, f.err
}

func (f *fakeMailAlertSwitch) Status(_ context.Context, identityID string) (MailAlertStatus, error) {
	f.identities = append(f.identities, identityID)
	return f.status, f.err
}

func (f *fakeMailAlertSwitch) SetEnabled(context.Context, string, bool) (MailAlertStatus, error) {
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
	if len(service.changes) != 1 || service.changes[0].Enabled == nil || !*service.changes[0].Enabled {
		t.Errorf("changes = %+v, want one switch on", service.changes)
	}
}

// The alerts are the signed-in person's: no route takes an identity, a body naming another is
// refused before the service is asked, and a query string naming one is not read.
func TestMailAlertAPIRejectsAnotherIdentity(t *testing.T) {
	for _, body := range []string{``, `{}`, `{"enabled":"yes"}`, `{"memory":1}`, `{"enabled":true,"identity_id":"person-2"}`} {
		service := &fakeMailAlertSwitch{}
		if rec := mailAlertRequest(t, service, http.MethodPut, "/api/mail-alert", body); rec.Code != http.StatusBadRequest || len(service.changes) != 0 {
			t.Errorf("PUT %q = %d, changes %+v", body, rec.Code, service.changes)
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

// "Avvisami per…" holds at most 300 characters, counted after the trim: 300 emoji are 1,200 bytes
// and pass, and 301 accented letters are refused before the service is asked.
func TestMailAlertSentenceTooLongIs400(t *testing.T) {
	emoji := strings.Repeat("📬", 300)
	for _, c := range []struct {
		body, want string
		code       int
	}{
		{`{"sentence":" ` + emoji + `\n"}`, emoji, http.StatusOK},
		{`{"sentence":"` + strings.Repeat("è", 300) + `"}`, strings.Repeat("è", 300), http.StatusOK},
		{`{"sentence":" \tclienti\u0000 urgenti \n"}`, "clienti urgenti", http.StatusOK},
		{`{"sentence":"   "}`, "", http.StatusOK},
		{`{"sentence":"` + strings.Repeat("è", 301) + `"}`, "", http.StatusBadRequest},
		{`{"sentence":5}`, "", http.StatusBadRequest},
	} {
		service := &fakeMailAlertSwitch{}
		rec := mailAlertRequest(t, service, http.MethodPut, "/api/mail-alert", c.body)
		if rec.Code != c.code {
			t.Fatalf("PUT %d runes = %d: %s", utf8.RuneCountInString(c.body), rec.Code, rec.Body)
		}
		if c.code != http.StatusOK {
			if len(service.changes) != 0 {
				t.Fatalf("a refused sentence reached the service: %+v", service.changes)
			}
			continue
		}
		if len(service.changes) != 1 || service.changes[0].Sentence == nil || *service.changes[0].Sentence != c.want ||
			service.changes[0].Enabled != nil || service.identities[0] != "person-1" {
			t.Fatalf("changes %+v, identities %v", service.changes, service.identities)
		}
	}
	if rec := mailAlertRequest(t, &fakeMailAlertSwitch{}, http.MethodPut, "/api/mail-alert",
		`{"sentence":"`+strings.Repeat("è", 301)+`"}`); !strings.Contains(rec.Body.String(), "sentence_too_long") {
		t.Fatalf("body %s", rec.Body)
	}
}

// Each field alone, all four, and none: one service call carries what was given and nothing else,
// and false is a value, not an absent field.
func TestMailAlertArmsRoundTrip(t *testing.T) {
	for _, c := range []struct {
		body string
		want string
	}{
		{`{"enabled":true}`, "enabled=true"},
		{`{"enabled":false}`, "enabled=false"},
		{`{"sentence":"clienti"}`, "sentence=clienti"},
		{`{"memory":true}`, "memory=true"},
		{`{"memory":false}`, "memory=false"},
		{`{"documents":true}`, "documents=true"},
		{`{"documents":false}`, "documents=false"},
		{`{"enabled":true,"sentence":"clienti","memory":true,"documents":false}`, "enabled=true sentence=clienti memory=true documents=false"},
	} {
		service := &fakeMailAlertSwitch{status: MailAlertStatus{Memory: true}}
		rec := mailAlertRequest(t, service, http.MethodPut, "/api/mail-alert", c.body)
		if rec.Code != http.StatusOK || len(service.changes) != 1 {
			t.Fatalf("PUT %s = %d, %d calls", c.body, rec.Code, len(service.changes))
		}
		if got := describeChange(service.changes[0]); got != c.want {
			t.Errorf("PUT %s applied %q, want %q", c.body, got, c.want)
		}
		if !strings.Contains(rec.Body.String(), `"documents":false`) {
			t.Errorf("body %s lacks the arms", rec.Body)
		}
	}
	for _, body := range []string{`{}`, `{"memory":null}`} {
		service := &fakeMailAlertSwitch{}
		if rec := mailAlertRequest(t, service, http.MethodPut, "/api/mail-alert", body); rec.Code != http.StatusBadRequest || len(service.changes) != 0 {
			t.Errorf("PUT %s = %d, %d calls", body, rec.Code, len(service.changes))
		}
	}
	broken := &fakeMailAlertSwitch{err: errors.New("second write failed")}
	rec := mailAlertRequest(t, broken, http.MethodPut, "/api/mail-alert", `{"enabled":true,"sentence":"clienti"}`)
	if rec.Code != http.StatusInternalServerError || len(broken.changes) != 1 {
		t.Fatalf("a failed change = %d after %d calls: one call or none", rec.Code, len(broken.changes))
	}
}

func describeChange(c MailAlertChange) string {
	var parts []string
	if c.Enabled != nil {
		parts = append(parts, fmt.Sprintf("enabled=%t", *c.Enabled))
	}
	if c.Sentence != nil {
		parts = append(parts, "sentence="+*c.Sentence)
	}
	if c.Memory != nil {
		parts = append(parts, fmt.Sprintf("memory=%t", *c.Memory))
	}
	if c.Documents != nil {
		parts = append(parts, fmt.Sprintf("documents=%t", *c.Documents))
	}
	return strings.Join(parts, " ")
}
