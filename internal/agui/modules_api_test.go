package agui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/modules"
)

type fakeModules struct {
	off     bool
	by      string
	licence string
	err     error
}

func (f *fakeModules) On(_ context.Context, name string) bool { return name == modules.CRM && !f.off }

func (f *fakeModules) Names(context.Context) []string {
	if f.off {
		return []string{}
	}
	return []string{modules.CRM}
}

func (f *fakeModules) Installation(context.Context) (ModulesPage, error) {
	until := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	return ModulesPage{Installation: "3f0c", Modules: []ModuleStatus{
		{Name: modules.CRM, On: !f.off, Allowed: true, Reason: "trial", Until: &until, State: "running"},
	}}, f.err
}

func (f *fakeModules) SetLicence(_ context.Context, text, by string) error {
	if f.err != nil {
		return f.err
	}
	f.licence, f.by = text, by
	return nil
}

func (f *fakeModules) Switch(_ context.Context, name string, on bool, by string) error {
	if f.err != nil {
		return f.err
	}
	if name != modules.CRM {
		return modules.ErrUnknown
	}
	f.off, f.by = !on, by
	return nil
}

func moduleRequest(t *testing.T, m ModuleSwitch, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	s := NewServer(&scriptedRunner{}, nil, ServerConfig{})
	if m != nil {
		s.SetModules(m)
	}
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req.WithContext(identityctx.WithIdentityID(req.Context(), "admin-1")))
	return rec
}

func TestModulesAPISwitches(t *testing.T) {
	m := &fakeModules{}
	if rec := moduleRequest(t, m, http.MethodPut, "/api/admin/modules/crm", `{"on":false}`); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body)
	}
	if !m.off || m.by != "admin-1" {
		t.Fatalf("after PUT: off=%v by=%q", m.off, m.by)
	}
	rec := moduleRequest(t, m, http.MethodGet, "/api/admin/modules", "")
	if want := `{"installation":"3f0c","customer":"","modules":[{"name":"crm","on":false,"allowed":true,"reason":"trial","until":"2027-01-26T00:00:00Z","state":"running"}]}`; strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("GET = %s, want %s", rec.Body, want)
	}
}

func TestModulesAPIRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, target, body, want string
		service                  ModuleSwitch
		code                     int
	}{
		{"no such module", "/api/admin/modules/cmms", `{"on":true}`, "module_unknown", &fakeModules{}, http.StatusNotFound},
		{"no answer to on", "/api/admin/modules/crm", `{}`, "module_invalid", &fakeModules{}, http.StatusBadRequest},
		{"not a switch", "/api/admin/modules/crm", `{"on":"yes"}`, "module_invalid", &fakeModules{}, http.StatusBadRequest},
		{"not bought", "/api/admin/modules/crm", `{"on":true}`, "module_not_allowed", &fakeModules{err: modules.ErrNotAllowed}, http.StatusConflict},
		{"no licence in it", "/api/admin/licence", `{"licence":"ciao"}`, "licence_malformed", &fakeModules{err: modules.ErrMalformed}, http.StatusUnprocessableEntity},
		{"not ours", "/api/admin/licence", `{"licence":"x"}`, "licence_signature", &fakeModules{err: modules.ErrSignature}, http.StatusUnprocessableEntity},
		{"another's", "/api/admin/licence", `{"licence":"x"}`, "licence_other_installation", &fakeModules{err: modules.ErrOtherInstallation}, http.StatusUnprocessableEntity},
		{"expired", "/api/admin/licence", `{"licence":"x"}`, "licence_expired", &fakeModules{err: modules.ErrExpired}, http.StatusUnprocessableEntity},
		{"not a body", "/api/admin/licence", `[]`, "licence_malformed", &fakeModules{}, http.StatusBadRequest},
		{"licence, database down", "/api/admin/licence", `{"licence":"x"}`, "modules_unavailable", &fakeModules{err: errors.New("down")}, http.StatusBadGateway},
		{"licence, no database", "/api/admin/licence", `{"licence":"x"}`, "modules_unavailable", nil, http.StatusServiceUnavailable},
		{"database down", "/api/admin/modules/crm", `{"on":true}`, "modules_unavailable", &fakeModules{err: errors.New("down")}, http.StatusBadGateway},
		{"no database", "/api/admin/modules/crm", `{"on":true}`, "modules_unavailable", nil, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := moduleRequest(t, tc.service, http.MethodPut, tc.target, tc.body)
			if rec.Code != tc.code || !strings.Contains(rec.Body.String(), `"`+tc.want+`"`) {
				t.Fatalf("PUT %s %s = %d %s, want %d %s", tc.target, tc.body, rec.Code, rec.Body, tc.code, tc.want)
			}
		})
	}
}

func TestModulesAPIStoresALicence(t *testing.T) {
	m := &fakeModules{}
	rec := moduleRequest(t, m, http.MethodPut, "/api/admin/licence", `{"licence":"-----BEGIN"}`)
	if rec.Code != http.StatusNoContent || m.licence != "-----BEGIN" || m.by != "admin-1" {
		t.Fatalf("PUT = %d %s, licence %q by %q", rec.Code, rec.Body, m.licence, m.by)
	}
	if rec := moduleRequest(t, &fakeModules{err: errors.New("down")}, http.MethodGet, "/api/admin/modules", ""); rec.Code != http.StatusBadGateway {
		t.Fatalf("GET with the database down = %d", rec.Code)
	}
}

// Every CRM route says the module is off, before it says the CRM is missing.
func TestCRMRoutesAnswerModuleOff(t *testing.T) {
	for _, target := range []string{"/api/crm/summary", "/api/crm/companies", "/api/crm/settings/stages"} {
		off := moduleRequest(t, &fakeModules{off: true}, http.MethodGet, target, "")
		if off.Code != http.StatusNotFound || !strings.Contains(off.Body.String(), `"module_off"`) {
			t.Errorf("GET %s with the module off = %d %s", target, off.Code, off.Body)
		}
		on := moduleRequest(t, &fakeModules{}, http.MethodGet, target, "")
		if on.Code != http.StatusServiceUnavailable {
			t.Errorf("GET %s with the module on and no CRM = %d %s", target, on.Code, on.Body)
		}
	}
}

// The cockpit reads an empty list as "none is on", and a missing one as a daemon without modules.
func TestMeNamesTheModulesThatAreOn(t *testing.T) {
	for _, tc := range []struct {
		service ModuleSwitch
		want    string
	}{
		{&fakeModules{}, `"modules":["crm"]`},
		{&fakeModules{off: true}, `"modules":[]`},
		{nil, `"modules":["crm"]`},
	} {
		s := NewServer(&scriptedRunner{}, nil, ServerConfig{})
		s.SetIdentityAdmin(&fakeIdentityAdmin{})
		if tc.service != nil {
			s.SetModules(tc.service)
		}
		rec := httptest.NewRecorder()
		s.handleMe(rec, withPrincipal(httptest.NewRequest(http.MethodGet, "/api/me", nil), testLocalID))
		if !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("GET /api/me = %s, want %s", rec.Body, tc.want)
		}
	}
}
