package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
)

type fakeCRMTokens struct {
	token string
	err   error
	asked []string
}

func (f *fakeCRMTokens) AccessToken(_ context.Context, server string) (string, error) {
	f.asked = append(f.asked, server)
	return f.token, f.err
}

// relaticleUpsert answers like Relaticle 3.14.1's upsert, measured on 2026-12-05.
func relaticleUpsert(t *testing.T, status int, answer string, seen *[]*http.Request, bodies *[]map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("body is not JSON: %s", raw)
		}
		*seen = append(*seen, r)
		*bodies = append(*bodies, body)
		if status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "7")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCRMUpsertReachesOnlyItsRoute(t *testing.T) {
	var seen []*http.Request
	var bodies []map[string]any
	srv := relaticleUpsert(t, http.StatusCreated, `{"data":{"id":"01m93etvmvdz7c4mpgvednhtfm"}}`, &seen, &bodies)
	tokens := &fakeCRMTokens{token: "tok-operator"}
	u := NewCRMUpserter(srv.URL+"/", "crm", tokens, nil)

	answer, err := u.Upsert(context.Background(), "people", "  Grace@Navy.mil ", map[string]any{
		"name":          "Grace Hopper",
		"custom_fields": map[string]any{"emails": []string{"grace@navy.mil"}, "job_title": "Ammiraglia"},
		// A field the browser may not choose: the table sets match.field.
	})
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if answer.Status != http.StatusCreated || !strings.Contains(string(answer.Body), "01m93etv") {
		t.Fatalf("answer = %+v", answer)
	}
	r := seen[0]
	if r.URL.Path != "/api/v1/people/upsert" || r.Method != http.MethodPost {
		t.Fatalf("reached %s %s", r.Method, r.URL.Path)
	}
	if got := r.Header.Get("Authorization"); got != "Bearer tok-operator" {
		t.Fatalf("Authorization = %q", got)
	}
	if tokens.asked[0] != "crm" {
		t.Fatalf("token asked for %q", tokens.asked[0])
	}
	match, _ := bodies[0]["match"].(map[string]any)
	if match["field"] != "emails" || match["value"] != "Grace@Navy.mil" {
		t.Fatalf("match = %v", bodies[0]["match"])
	}
	// An import adds to a contact's emails and phones, as Relaticle's own import does (aura.patch).
	if bodies[0]["merge"] != true {
		t.Fatalf("merge = %v, want true", bodies[0]["merge"])
	}

	if _, err := u.Upsert(context.Background(), "companies", "acme.it", map[string]any{"name": "Acme"}); err != nil {
		t.Fatalf("companies: %v", err)
	}
	match, _ = bodies[1]["match"].(map[string]any)
	if seen[1].URL.Path != "/api/v1/companies/upsert" || match["field"] != "domains" {
		t.Fatalf("companies reached %s with %v", seen[1].URL.Path, match)
	}

	for _, entity := range []string{"opportunities", "notes", "tasks", "people/../users", ""} {
		if _, err := u.Upsert(context.Background(), entity, "x", nil); !errors.Is(err, mcp.ErrCRMNoRoute) {
			t.Errorf("%q: err = %v, want ErrCRMNoRoute", entity, err)
		}
	}
	if len(seen) != 2 {
		t.Fatalf("%d calls reached the CRM, want 2", len(seen))
	}
}

func TestCRMUpsertRefusesBeforeTheCall(t *testing.T) {
	var seen []*http.Request
	var bodies []map[string]any
	srv := relaticleUpsert(t, http.StatusCreated, `{}`, &seen, &bodies)
	u := NewCRMUpserter(srv.URL, "crm", &fakeCRMTokens{token: "t"}, nil)
	cases := map[string]struct {
		value string
		args  map[string]any
	}{
		"empty match":       {value: "  ", args: map[string]any{"name": "x"}},
		"long match":        {value: strings.Repeat("é", crmMatchMaxRunes+1), args: map[string]any{"name": "x"}},
		"match in the body": {value: "a@b.it", args: map[string]any{"match": map[string]any{"field": "name"}}},
		"merge in the body": {value: "a@b.it", args: map[string]any{"merge": false}},
		"field not taken":   {value: "a@b.it", args: map[string]any{"account_owner_id": "u1"}},
		"wrong kind":        {value: "a@b.it", args: map[string]any{"custom_fields": "not an object"}},
	}
	for name, c := range cases {
		if _, err := u.Upsert(context.Background(), "people", c.value, c.args); !errors.Is(err, mcp.ErrCRMBadArgument) {
			t.Errorf("%s: err = %v, want ErrCRMBadArgument", name, err)
		}
	}
	if len(seen) != 0 {
		t.Fatalf("%d refused writes reached the CRM", len(seen))
	}
}

func TestCRMUpsertWithoutAGrantIsNoCRM(t *testing.T) {
	var seen []*http.Request
	var bodies []map[string]any
	srv := relaticleUpsert(t, http.StatusCreated, `{}`, &seen, &bodies)
	u := NewCRMUpserter(srv.URL, "crm", &fakeCRMTokens{err: mcp.ErrOAuthAuthorizationRequired}, nil)
	_, err := u.Upsert(context.Background(), "people", "a@b.it", map[string]any{"name": "x"})
	if !errors.Is(err, mcp.ErrCRMUnavailable) {
		t.Fatalf("err = %v, want ErrCRMUnavailable", err)
	}
	if _, err := (CRMUpserter{}).Upsert(context.Background(), "people", "a@b.it", nil); !errors.Is(err, mcp.ErrCRMUnavailable) {
		t.Fatalf("unwired: err = %v", err)
	}
	if len(seen) != 0 {
		t.Fatal("a call left without a token")
	}
}

func TestCRMUpsertKeepsRelaticlesAnswer(t *testing.T) {
	cases := []struct {
		status  int
		answer  string
		wantErr bool
	}{
		{http.StatusOK, `{"data":{"id":"a"}}`, false},
		{http.StatusConflict, `{"message":"More than one record holds this emails value.","matches":["a","b"]}`, false},
		{http.StatusUnprocessableEntity, `{"message":"Il campo nome è obbligatorio."}`, false},
		{http.StatusTooManyRequests, `{"message":"Too Many Attempts."}`, false},
		{http.StatusUnauthorized, `{"message":"Unauthenticated."}`, true},
		{http.StatusInternalServerError, `{"message":"Server Error"}`, true},
		{http.StatusOK, `<html>`, true},
	}
	for _, c := range cases {
		var seen []*http.Request
		var bodies []map[string]any
		srv := relaticleUpsert(t, c.status, c.answer, &seen, &bodies)
		answer, err := NewCRMUpserter(srv.URL, "crm", &fakeCRMTokens{token: "t"}, nil).
			Upsert(context.Background(), "people", "a@b.it", map[string]any{"name": "x"})
		if c.wantErr {
			if err == nil {
				t.Errorf("%d %s: no error", c.status, c.answer)
			}
			continue
		}
		if err != nil || answer.Status != c.status || string(answer.Body) != c.answer {
			t.Errorf("%d: answer = %+v, err = %v", c.status, answer, err)
		}
		if c.status == http.StatusTooManyRequests && answer.RetryAfter != "7" {
			t.Errorf("Retry-After = %q", answer.RetryAfter)
		}
	}
}

// A row's markup goes as it was typed: escaped, each `<`, `>` and `&` takes six bytes, and a row
// Aura took would pass the service's limit on a body, the same as Aura's own.
func TestCRMUpsertSendsMarkupAsItWasTyped(t *testing.T) {
	var sent []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	const note = `{"notes":"<p>R&D</p>"}`
	_, err := NewCRMUpserter(srv.URL, "crm", &fakeCRMTokens{token: "t"}, nil).Upsert(t.Context(), "people", "a@b.it",
		map[string]any{"name": json.RawMessage(`"A & <B>"`), "custom_fields": json.RawMessage(note)})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"A & <B>"`, note} {
		if !strings.Contains(string(sent), want) {
			t.Errorf("sent %s, want %s in it as it was", sent, want)
		}
	}
}

// The service refuses a body over its limit in plain text, before any route of its own.
func TestCRMUpsertSaysARowIsTooLong(t *testing.T) {
	var seen []*http.Request
	var bodies []map[string]any
	srv := relaticleUpsert(t, http.StatusRequestEntityTooLarge, "request body too large\n", &seen, &bodies)
	_, err := NewCRMUpserter(srv.URL, "crm", &fakeCRMTokens{token: "t"}, nil).
		Upsert(t.Context(), "people", "a@b.it", map[string]any{"name": "x"})
	if !errors.Is(err, mcp.ErrCRMTooLong) {
		t.Fatalf("err = %v, want ErrCRMTooLong", err)
	}
}
