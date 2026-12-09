package mcptools

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
)

type restCall struct {
	method, path, auth, role, body string
}

// relaticleREST answers an overlay route with status and body, recording each call.
func relaticleREST(t *testing.T, status int, answer string, calls *[]restCall) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		*calls = append(*calls, restCall{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get(crmRoleHeader), string(raw)})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCRMStagesReadAndChangeOnTheOverlayRoute(t *testing.T) {
	var calls []restCall
	srv := relaticleREST(t, http.StatusOK, `{"data":{"stages":[]}}`, &calls)
	stages := NewCRMOptions(srv.URL, "crm", &fakeCRMTokens{token: "tok"}, &fakeAdmins{admin: map[string]bool{"operator": true}})

	if answer, err := stages.Stages(asIdentity("operator")); err != nil || answer.Status != http.StatusOK {
		t.Fatalf("read: %+v %v", answer, err)
	}
	change := mcp.CRMOptionChange{Options: []mcp.CRMOption{{ID: "01a", Name: "  Contatto ", Was: "Prospezione"}, {Name: "Nuova"}}}
	if _, err := stages.SetStages(asIdentity("operator"), change); err != nil {
		t.Fatalf("change: %v", err)
	}
	if calls[0].method != http.MethodGet || calls[1].method != http.MethodPut {
		t.Fatalf("methods %s %s", calls[0].method, calls[1].method)
	}
	for _, call := range calls {
		if call.path != "/api/v1/aura/stages" || call.auth != "Bearer tok" || call.role != crmRoleAdmin {
			t.Fatalf("call = %+v", call)
		}
	}
	// Relaticle requires `removed` even when nothing is removed, and the names arrive trimmed.
	const want = `{"options":[{"id":"01a","name":"Contatto","was":"Prospezione"},{"name":"Nuova"}],"removed":[]}`
	if calls[1].body != want {
		t.Fatalf("body %s\nwant %s", calls[1].body, want)
	}
}

// An absent description keeps the stored one, an empty one clears it: the two must not merge on the wire.
func TestCRMOptionChangeOmitsAnAbsentDescription(t *testing.T) {
	var calls []restCall
	srv := relaticleREST(t, http.StatusOK, `{"data":{"options":[]}}`, &calls)
	stages := NewCRMOptions(srv.URL, "crm", &fakeCRMTokens{token: "tok"}, &fakeAdmins{admin: map[string]bool{"operator": true}})
	cleared, text := "", "Ricerca di un nuovo cliente."
	change := mcp.CRMOptionChange{Options: []mcp.CRMOption{
		{ID: "01a", Name: "Prospezione", Was: "Prospezione"},
		{ID: "01b", Name: "Qualifica", Was: "Qualifica", Description: &cleared},
		{ID: "01c", Name: "Proposta", Was: "Proposta", Description: &text},
	}}
	if _, err := stages.SetStages(asIdentity("operator"), change); err != nil {
		t.Fatalf("change: %v", err)
	}
	const want = `{"options":[{"id":"01a","name":"Prospezione","was":"Prospezione"},` +
		`{"id":"01b","name":"Qualifica","was":"Qualifica","description":""},` +
		`{"id":"01c","name":"Proposta","was":"Proposta","description":"Ricerca di un nuovo cliente."}],"removed":[]}`
	if calls[len(calls)-1].body != want {
		t.Fatalf("body %s\nwant %s", calls[len(calls)-1].body, want)
	}
}

// A choice field's options take the field's own route; its id and entity are checked first.
func TestCRMFieldOptionsReadAndChangeOnTheFieldsRoute(t *testing.T) {
	var calls []restCall
	srv := relaticleREST(t, http.StatusOK, `{"data":{"options":[]}}`, &calls)
	options := NewCRMOptions(srv.URL, "crm", &fakeCRMTokens{token: "tok"}, &fakeAdmins{admin: map[string]bool{"operator": true}})
	ctx := asIdentity("operator")
	if _, err := options.FieldOptions(ctx, "companies", "01fld"); err != nil {
		t.Fatalf("read: %v", err)
	}
	change := mcp.CRMOptionChange{Options: []mcp.CRMOption{{ID: "01a", Name: "Fiera", Was: "Fiera", Color: "#ff5454"}, {Name: " Web "}}}
	if _, err := options.SetFieldOptions(ctx, "people", "01fld", change); err != nil {
		t.Fatalf("change: %v", err)
	}
	want := []restCall{
		{http.MethodGet, "/api/v1/aura/fields/company/01fld/options", "Bearer tok", crmRoleAdmin, ""},
		{http.MethodPut, "/api/v1/aura/fields/people/01fld/options", "Bearer tok", crmRoleAdmin,
			`{"options":[{"id":"01a","name":"Fiera","was":"Fiera","color":"#ff5454"},{"name":"Web"}],"removed":[]}`},
	}
	if len(calls) != len(want) || calls[0] != want[0] || calls[1] != want[1] {
		t.Fatalf("calls = %+v, want %+v", calls, want)
	}
	gone := relaticleREST(t, http.StatusNotFound, `{"message":"gone"}`, &calls)
	if answer, err := NewCRMOptions(gone.URL, "crm", &fakeCRMTokens{token: "tok"}, nil).FieldOptions(ctx, "people", "01fld"); err != nil || answer.Status != http.StatusNotFound {
		t.Fatalf("a field gone: %+v %v", answer, err)
	}
	if _, err := options.SetFieldOptions(ctx, "people", "../stages", change); !errors.Is(err, mcp.ErrCRMBadArgument) {
		t.Fatalf("a path for an id: %v", err)
	}
	if _, err := options.FieldOptions(ctx, "notes", "01fld"); !errors.Is(err, mcp.ErrCRMNoRoute) {
		t.Fatalf("an entity without settings: %v", err)
	}
}

func TestCRMStagesKeepRelaticlesRefusals(t *testing.T) {
	change := mcp.CRMOptionChange{Options: []mcp.CRMOption{{Name: "Nuova"}}}
	for _, status := range []int{http.StatusForbidden, http.StatusUnprocessableEntity, http.StatusTooManyRequests} {
		var calls []restCall
		srv := relaticleREST(t, status, `{"message":"no"}`, &calls)
		answer, err := NewCRMOptions(srv.URL, "crm", &fakeCRMTokens{token: "t"}, nil).SetStages(context.Background(), change)
		if err != nil || answer.Status != status || string(answer.Body) != `{"message":"no"}` {
			t.Errorf("%d: %+v %v", status, answer, err)
		}
	}
	for _, status := range []int{http.StatusInternalServerError, http.StatusNotFound} {
		var calls []restCall
		srv := relaticleREST(t, status, `{}`, &calls)
		if _, err := NewCRMOptions(srv.URL, "crm", &fakeCRMTokens{token: "t"}, nil).SetStages(context.Background(), change); err == nil {
			t.Errorf("%d passed as an answer", status)
		}
	}
}

func TestCRMStagesRefuseABadListBeforeTheCall(t *testing.T) {
	var calls []restCall
	srv := relaticleREST(t, http.StatusOK, `{}`, &calls)
	stages := NewCRMOptions(srv.URL, "crm", &fakeCRMTokens{token: "t"}, nil)
	many := make([]mcp.CRMOption, crmOptionsMax+1)
	for i := range many {
		many[i] = mcp.CRMOption{Name: "s"}
	}
	for name, change := range map[string]mcp.CRMOptionChange{
		"no option":         {},
		"a blank name":      {Options: []mcp.CRMOption{{Name: "  "}}},
		"a name too long":   {Options: []mcp.CRMOption{{Name: strings.Repeat("é", crmFieldNameMaxRunes+1)}}},
		"an id without was": {Options: []mcp.CRMOption{{ID: "01a", Name: "x"}}},
		"was without an id": {Options: []mcp.CRMOption{{Name: "x", Was: "y"}}},
		"too many":          {Options: many},
	} {
		if _, err := stages.SetStages(context.Background(), change); !errors.Is(err, mcp.ErrCRMBadArgument) {
			t.Errorf("%s: %v, want ErrCRMBadArgument", name, err)
		}
	}
	if len(calls) != 0 {
		t.Fatalf("%d bad lists reached the CRM", len(calls))
	}
	if _, err := NewCRMOptions(srv.URL, "crm", &fakeCRMTokens{err: mcp.ErrOAuthAuthorizationRequired}, nil).Stages(context.Background()); !errors.Is(err, mcp.ErrCRMUnavailable) {
		t.Fatalf("no grant: %v", err)
	}
}
