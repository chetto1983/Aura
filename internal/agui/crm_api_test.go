package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

type crmCall struct {
	identity, entity, verb string
	args                   map[string]any
}

type stubCRM struct {
	payload mcp.ToolPayload
	err     error
	calls   []crmCall
}

func (s *stubCRM) Call(ctx context.Context, entity, verb string, args map[string]any) (mcp.ToolPayload, error) {
	s.calls = append(s.calls, crmCall{identityctx.IdentityID(ctx), entity, verb, args})
	return s.payload, s.err
}

func crmServer(records CRMRecords) http.Handler {
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	if records != nil {
		s.SetCRM(records)
	}
	return s.Mux()
}

// crmGet sends target as identity; an empty identity sends no principal at all.
func crmGet(t *testing.T, handler http.Handler, identity, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if identity != "" {
		req = withPrincipal(req, identity)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func crmErrorCode(t *testing.T, rec *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return body
}

// A failure never reads as an empty list: a refusal, a missing CRM and a broken call each have
// their own status, and Relaticle's own words reach the person.
func TestCRMErrorsAreNotEmptyResults(t *testing.T) {
	refusal := mcp.DecodeToolCallError("crm", "get-people-tool", "Persona con ID [x] non trovata.")
	for name, c := range map[string]struct {
		records CRMRecords
		status  int
		code    string
	}{
		"not wired":   {nil, http.StatusServiceUnavailable, "crm_unavailable"},
		"not mounted": {&stubCRM{err: mcp.ErrCRMUnavailable}, http.StatusServiceUnavailable, "crm_unavailable"},
		"no route":    {&stubCRM{err: mcp.ErrCRMNoRoute}, http.StatusNotFound, "not_found"},
		"refused":     {&stubCRM{err: refusal}, http.StatusUnprocessableEntity, "crm_refused"},
		"transport":   {&stubCRM{err: errors.New("dial tcp: connection refused")}, http.StatusBadGateway, "crm_unreachable"},
		"not json":    {&stubCRM{payload: mcp.ToolPayload{Text: "ok"}}, http.StatusBadGateway, "crm_unreadable"},
	} {
		rec := crmGet(t, crmServer(c.records), "id-1", "/api/crm/people/01abc")
		body := crmErrorCode(t, rec)
		if rec.Code != c.status || body["error"] != c.code {
			t.Errorf("%s: %d %v, want %d %s", name, rec.Code, body, c.status, c.code)
		}
		if name == "refused" && body["message"] != "Persona con ID [x] non trovata." {
			t.Errorf("refused: message %q, want Relaticle's own", body["message"])
		}
	}
}

// The call runs as the signed-in person, never as the local identity a request without a
// principal would otherwise fall back to.
func TestCRMCallRunsAsThePrincipal(t *testing.T) {
	records := &stubCRM{payload: mcp.ToolPayload{Structured: json.RawMessage(`{"items":[],"total":0}`)}}
	handler := crmServer(records)

	if rec := crmGet(t, handler, "", "/api/crm/people"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no principal: %d, want 401", rec.Code)
	}
	rec := crmGet(t, handler, "bruno", "/api/crm/people")
	if rec.Code != http.StatusOK || rec.Body.String() != `{"items":[],"total":0}` {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	if len(records.calls) != 1 || records.calls[0].identity != "bruno" {
		t.Fatalf("calls %+v, want one as bruno", records.calls)
	}
}

// Every route names its entity and verb; the query string shapes only the arguments.
func TestCRMRoutesNameAnEntityAndAVerb(t *testing.T) {
	filter := url.QueryEscape(`{"job_title":{"$eq":"CEO"}}`)
	for _, c := range []struct {
		target, entity, verb string
		args                 map[string]any
	}{
		{"/api/crm/people", "people", mcp.CRMList, map[string]any{"per_page": 25, "page": 1}},
		{"/api/crm/companies?page=3&sort=-name&q=+Bianchi+", "companies", mcp.CRMList,
			map[string]any{"per_page": 25, "page": 3, "sort": map[string]any{"field": "name", "direction": "desc"}, "q": "Bianchi"}},
		{"/api/crm/people?sort=updated_at", "people", mcp.CRMList,
			map[string]any{"per_page": 25, "page": 1, "sort": map[string]any{"field": "updated_at", "direction": "asc"}}},
		{"/api/crm/companies?include=peopleCount,opportunitiesCount", "companies", mcp.CRMList,
			map[string]any{"per_page": 25, "page": 1, "include": []string{"peopleCount", "opportunitiesCount"}}},
		{"/api/crm/people?filter=" + filter, "people", mcp.CRMList,
			map[string]any{"per_page": 25, "page": 1, "filter": map[string]any{"job_title": map[string]any{"$eq": "CEO"}}}},
		{"/api/crm/opportunities/01opp?include=company,notes", "opportunities", mcp.CRMShow,
			map[string]any{"id": "01opp", "include": []string{"company", "notes"}}},
		{"/api/crm/schema/tasks", "tasks", mcp.CRMSchema, nil},
		{"/api/crm/pipeline", "opportunities", mcp.CRMPipeline, nil},
	} {
		records := &stubCRM{payload: mcp.ToolPayload{Text: `{}`}}
		rec := crmGet(t, crmServer(records), "id-1", c.target)
		if rec.Code != http.StatusOK || len(records.calls) != 1 {
			t.Fatalf("%s: %d, %d calls", c.target, rec.Code, len(records.calls))
		}
		got := records.calls[0]
		gotArgs, _ := json.Marshal(got.args)
		wantArgs, _ := json.Marshal(c.args)
		if got.entity != c.entity || got.verb != c.verb || string(gotArgs) != string(wantArgs) {
			t.Errorf("%s: %s %s %s, want %s %s %s", c.target, got.entity, got.verb, gotArgs, c.entity, c.verb, wantArgs)
		}
	}
}

// Bad input stops at the route, before any call.
func TestCRMRoutesRefuseBadInput(t *testing.T) {
	for _, target := range []string{
		"/api/crm/people?page=0",
		"/api/crm/people?page=1000001",
		"/api/crm/people?page=abc",
		"/api/crm/people?sort=name%3Bdrop",
		"/api/crm/people?sort=" + strings.Repeat("a", 65),
		"/api/crm/people?filter=" + url.QueryEscape(`["not","an","object"]`),
		"/api/crm/people?filter=" + url.QueryEscape(`{}`),
		"/api/crm/people?filter=" + url.QueryEscape(`{"name":"`+strings.Repeat("x", crmMaxFilterBytes)+`"}`),
		"/api/crm/people/01abc?include=a,b,c,d,e,f",
		"/api/crm/people?include=Company",
		"/api/crm/people/01abc?include=Notes",
		"/api/crm/people/" + url.PathEscape("../x"),
		"/api/crm/people/" + strings.Repeat("a", 65),
	} {
		records := &stubCRM{}
		rec := crmGet(t, crmServer(records), "id-1", target)
		if rec.Code != http.StatusBadRequest || len(records.calls) != 0 {
			t.Errorf("%s: %d with %d calls, want 400 and none", target, rec.Code, len(records.calls))
		}
	}
}
