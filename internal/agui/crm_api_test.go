package agui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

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
		"busy":        {&stubCRM{err: fmt.Errorf("calling \"tools/call\": %w", &mcp.BusyError{RetryAfter: 41 * time.Second})}, http.StatusTooManyRequests, "crm_busy"},
		"not json":    {&stubCRM{payload: mcp.ToolPayload{Text: "ok"}}, http.StatusBadGateway, "crm_unreadable"},
	} {
		rec := crmGet(t, crmServer(c.records), "id-1", "/api/crm/people/01abc")
		body := crmErrorCode(t, rec)
		if rec.Code != c.status || body["error"] != c.code {
			t.Errorf("%s: %d %v, want %d %s", name, rec.Code, body, c.status, c.code)
		}
		if name == "busy" && rec.Header().Get("Retry-After") != "41" {
			t.Errorf("busy: Retry-After %q, want what the CRM asked", rec.Header().Get("Retry-After"))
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

// A schema's fields reach the form in the CRM's order: the text keeps it, the structured
// content the SDK decoded into a map does not.
func TestCRMAnswerKeepsTheCRMsKeyOrder(t *testing.T) {
	text := `{"custom_fields":{"emails":{},"phone_number":{},"job_title":{},"aura_ultimo":{}}}`
	records := &stubCRM{payload: mcp.ToolPayload{
		Structured: json.RawMessage(`{"custom_fields":{"aura_ultimo":{},"emails":{},"job_title":{},"phone_number":{}}}`),
		Text:       text,
	}}
	rec := crmGet(t, crmServer(records), "id-1", "/api/crm/schema/people")
	if rec.Code != http.StatusOK || rec.Body.String() != text {
		t.Fatalf("schema: %d %s, want the text as sent", rec.Code, rec.Body.String())
	}
	records.payload = mcp.ToolPayload{Structured: json.RawMessage(`{"total":0}`), Text: "Found 0 people."}
	if rec := crmGet(t, crmServer(records), "id-1", "/api/crm/people"); rec.Body.String() != `{"total":0}` {
		t.Fatalf("prose text: %s, want the structured content", rec.Body.String())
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
		{"/api/crm/summary", "", mcp.CRMSummary, nil},
		{"/api/crm/history/people/01pe", "people", mcp.CRMHistory, map[string]any{"record_id": "01pe", "page": 1}},
		{"/api/crm/history/opportunities/01op?page=2", "opportunities", mcp.CRMHistory, map[string]any{"record_id": "01op", "page": 2}},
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
		"/api/crm/people/01abc?include=" + strings.Repeat("a,", crmMaxIncludes) + "a",
		"/api/crm/people?include=Company",
		"/api/crm/people/01abc?include=Notes",
		"/api/crm/people/" + url.PathEscape("../x"),
		"/api/crm/people/" + strings.Repeat("a", 65),
		"/api/crm/history/people/01pe?page=0",
		"/api/crm/history/people/" + strings.Repeat("a", 65),
	} {
		records := &stubCRM{}
		rec := crmGet(t, crmServer(records), "id-1", target)
		if rec.Code != http.StatusBadRequest || len(records.calls) != 0 {
			t.Errorf("%s: %d with %d calls, want 400 and none", target, rec.Code, len(records.calls))
		}
	}
}

func crmSend(t *testing.T, handler http.Handler, method, target, contentType, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := withPrincipal(httptest.NewRequest(method, target, strings.NewReader(body)), "id-1")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// A write reaches the caller with its values byte for byte, and an update's id is the path's.
func TestCRMWritesKeepTheBodyAsWritten(t *testing.T) {
	// Top-level keys in Go's map order; the values inside stay as sent, a 18-digit number included.
	const fields = `{"company_id":"01co","custom_fields":{"job_title":"CFO","amount":123456789012345678,"close_date":"2026-12-22","emails":["l@b.it"]},"name":"Laura Bianchi"}`
	for _, c := range []struct {
		method, target, verb string
		wantID               string
	}{
		{http.MethodPost, "/api/crm/people", mcp.CRMCreate, ""},
		{http.MethodPatch, "/api/crm/people/01pe", mcp.CRMUpdate, "01pe"},
	} {
		records := &stubCRM{payload: mcp.ToolPayload{Text: `{"data":{}}`}}
		rec := crmSend(t, crmServer(records), c.method, c.target, "application/json", fields)
		if rec.Code != http.StatusOK || len(records.calls) != 1 {
			t.Fatalf("%s: %d %s, %d calls", c.target, rec.Code, rec.Body.String(), len(records.calls))
		}
		got := records.calls[0]
		if got.entity != "people" || got.verb != c.verb || got.identity != "id-1" {
			t.Errorf("%s: %+v", c.target, got)
		}
		id, hasID := got.args["id"]
		if c.wantID == "" && hasID || c.wantID != "" && string(mustJSON(t, id)) != `"`+c.wantID+`"` {
			t.Errorf("%s: id %v", c.target, id)
		}
		delete(got.args, "id")
		if sent := mustJSON(t, got.args); string(sent) != fields {
			t.Errorf("%s: sent %s, want %s", c.target, sent, fields)
		}
	}
}

// A delete names the path's record alone: a body is not read, and a bad id never reaches the
// caller.
func TestCRMDeleteNamesThePathRecordAlone(t *testing.T) {
	records := &stubCRM{payload: mcp.ToolPayload{Text: `{"deleted":true}`}}
	rec := crmSend(t, crmServer(records), http.MethodDelete, "/api/crm/companies/01co", "application/json", `{"id":"01other"}`)
	if rec.Code != http.StatusOK || len(records.calls) != 1 {
		t.Fatalf("delete: %d %s, %d calls", rec.Code, rec.Body.String(), len(records.calls))
	}
	got := records.calls[0]
	if got.entity != "companies" || got.verb != mcp.CRMDelete || string(mustJSON(t, got.args)) != `{"id":"01co"}` {
		t.Errorf("delete reached %+v", got)
	}
	for _, target := range []string{"/api/crm/people/" + url.PathEscape("../x"), "/api/crm/people/" + strings.Repeat("a", 65)} {
		records := &stubCRM{}
		if rec := crmSend(t, crmServer(records), http.MethodDelete, target, "", ""); rec.Code != http.StatusBadRequest || len(records.calls) != 0 {
			t.Errorf("%s: %d with %d calls, want 400 and none", target, rec.Code, len(records.calls))
		}
	}
}

// A body that is not one JSON object of the right media type, or an update that names its own id,
// never reaches the caller.
func TestCRMWritesRefuseBadBodies(t *testing.T) {
	for _, c := range []struct{ method, target, contentType, body string }{
		{http.MethodPost, "/api/crm/people", "text/plain", `{"name":"x"}`},
		{http.MethodPost, "/api/crm/people", "application/x-www-form-urlencoded", `name=x`},
		{http.MethodPost, "/api/crm/people", "application/json", ``},
		{http.MethodPost, "/api/crm/people", "application/json", `null`},
		{http.MethodPost, "/api/crm/people", "application/json", `["name"]`},
		{http.MethodPost, "/api/crm/people", "application/json", `{"name":"a"}{"name":"b"}`},
		{http.MethodPatch, "/api/crm/people/01pe", "application/json", `{"id":"01other","name":"x"}`},
		{http.MethodPatch, "/api/crm/people/" + url.PathEscape("../x"), "application/json", `{"name":"x"}`},
	} {
		records := &stubCRM{}
		rec := crmSend(t, crmServer(records), c.method, c.target, c.contentType, c.body)
		if rec.Code != http.StatusBadRequest || len(records.calls) != 0 {
			t.Errorf("%s %s %.40q: %d with %d calls, want 400 and none", c.method, c.target, c.body, rec.Code, len(records.calls))
		}
	}
}

// The longest note reaches the CRM, whatever JSON writes in more than a byte; what is longer is told so, and is
// not called a request nobody understood.
func TestCRMWritesTakeTheLongestNote(t *testing.T) {
	note := func(text string) string {
		return `{"title":"Lunga","custom_fields":{"body":` + string(mustJSON(t, text)) + `}}`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crmServer(&stubCRM{payload: mcp.ToolPayload{Text: `{"data":{"id":"01no"}}`}}).ServeHTTP(w, withPrincipal(r, "id-1"))
	}))
	defer server.Close()
	for _, c := range []struct {
		method, target, body, code string
		want                       int
	}{
		{http.MethodPost, "/api/crm/notes", note(strings.Repeat("&\"", 100_000)), "", http.StatusOK},
		{http.MethodPatch, "/api/crm/notes/01no", note(strings.Repeat("è", 100_000)), "", http.StatusOK},
		{http.MethodPost, "/api/crm/notes", note(strings.Repeat("x", crmRecordMaxBytes)), "crm_too_long", http.StatusRequestEntityTooLarge},
		{http.MethodPatch, "/api/crm/notes/01no", note(strings.Repeat("x", 12<<20)), "crm_too_long", http.StatusRequestEntityTooLarge},
		{http.MethodPost, "/api/crm/notes", strings.Repeat("x", crmRecordMaxBytes+1), "invalid_json", http.StatusBadRequest},
	} {
		req, err := http.NewRequestWithContext(t.Context(), c.method, server.URL+c.target, strings.NewReader(c.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %d bytes: %v", c.method, len(c.body), err)
		}
		var said map[string]any
		err = json.NewDecoder(response.Body).Decode(&said)
		_ = response.Body.Close()
		if code, _ := said["error"].(string); err != nil || response.StatusCode != c.want || code != c.code {
			t.Errorf("%s %d bytes: %d %v, want %d %q", c.method, len(c.body), response.StatusCode, said, c.want, c.code)
		}
	}
}

// The caller's refusal of a field is the person's mistake, 400, not the CRM's.
func TestCRMWriteOfAFieldTheEntityDoesNotTake(t *testing.T) {
	records := &stubCRM{err: errors.Join(mcp.ErrCRMBadArgument, errors.New("stage"))}
	rec := crmSend(t, crmServer(records), http.MethodPost, "/api/crm/people", "application/json", `{"stage":"x"}`)
	if body := crmErrorCode(t, rec); rec.Code != http.StatusBadRequest || body["error"] != "invalid_body" {
		t.Errorf("%d %v, want 400 invalid_body", rec.Code, body)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
