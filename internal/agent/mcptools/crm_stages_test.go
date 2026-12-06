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

type stagesCall struct {
	method, path, auth, role, body string
}

// relaticleStages answers the overlay's stages route with status and body, recording each call.
func relaticleStages(t *testing.T, status int, answer string, calls *[]stagesCall) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		*calls = append(*calls, stagesCall{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get(crmRoleHeader), string(raw)})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCRMStagesReadAndChangeOnTheOverlayRoute(t *testing.T) {
	var calls []stagesCall
	srv := relaticleStages(t, http.StatusOK, `{"data":{"stages":[]}}`, &calls)
	stages := NewCRMStages(srv.URL, "crm", &fakeCRMTokens{token: "tok"}, &fakeAdmins{admin: map[string]bool{"operator": true}})

	if answer, err := stages.Stages(asIdentity("operator")); err != nil || answer.Status != http.StatusOK {
		t.Fatalf("read: %+v %v", answer, err)
	}
	change := mcp.CRMStageChange{Options: []mcp.CRMStageOption{{ID: "01a", Name: "  Contatto ", Was: "Prospezione"}, {Name: "Nuova"}}}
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

func TestCRMStagesKeepRelaticlesRefusals(t *testing.T) {
	change := mcp.CRMStageChange{Options: []mcp.CRMStageOption{{Name: "Nuova"}}}
	for _, status := range []int{http.StatusForbidden, http.StatusUnprocessableEntity, http.StatusTooManyRequests} {
		var calls []stagesCall
		srv := relaticleStages(t, status, `{"message":"no"}`, &calls)
		answer, err := NewCRMStages(srv.URL, "crm", &fakeCRMTokens{token: "t"}, nil).SetStages(context.Background(), change)
		if err != nil || answer.Status != status || string(answer.Body) != `{"message":"no"}` {
			t.Errorf("%d: %+v %v", status, answer, err)
		}
	}
	for _, status := range []int{http.StatusInternalServerError, http.StatusNotFound} {
		var calls []stagesCall
		srv := relaticleStages(t, status, `{}`, &calls)
		if _, err := NewCRMStages(srv.URL, "crm", &fakeCRMTokens{token: "t"}, nil).SetStages(context.Background(), change); err == nil {
			t.Errorf("%d passed as an answer", status)
		}
	}
}

func TestCRMStagesRefuseABadListBeforeTheCall(t *testing.T) {
	var calls []stagesCall
	srv := relaticleStages(t, http.StatusOK, `{}`, &calls)
	stages := NewCRMStages(srv.URL, "crm", &fakeCRMTokens{token: "t"}, nil)
	many := make([]mcp.CRMStageOption, crmStagesMax+1)
	for i := range many {
		many[i] = mcp.CRMStageOption{Name: "s"}
	}
	for name, change := range map[string]mcp.CRMStageChange{
		"no stage":          {},
		"a blank name":      {Options: []mcp.CRMStageOption{{Name: "  "}}},
		"a name too long":   {Options: []mcp.CRMStageOption{{Name: strings.Repeat("é", crmStageNameMaxRunes+1)}}},
		"an id without was": {Options: []mcp.CRMStageOption{{ID: "01a", Name: "x"}}},
		"was without an id": {Options: []mcp.CRMStageOption{{Name: "x", Was: "y"}}},
		"too many":          {Options: many},
	} {
		if _, err := stages.SetStages(context.Background(), change); !errors.Is(err, mcp.ErrCRMBadArgument) {
			t.Errorf("%s: %v, want ErrCRMBadArgument", name, err)
		}
	}
	if len(calls) != 0 {
		t.Fatalf("%d bad lists reached the CRM", len(calls))
	}
	if _, err := NewCRMStages(srv.URL, "crm", &fakeCRMTokens{err: mcp.ErrOAuthAuthorizationRequired}, nil).Stages(context.Background()); !errors.Is(err, mcp.ErrCRMUnavailable) {
		t.Fatalf("no grant: %v", err)
	}
}
