package mcptools

import (
	"errors"
	"net/http"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
)

func TestCRMFieldsCallTheOverlayAsTheIdentity(t *testing.T) {
	var calls []restCall
	srv := relaticleREST(t, http.StatusOK, `{"data":{"fields":[]}}`, &calls)
	fields := NewCRMFields(srv.URL, "crm", &fakeCRMTokens{token: "tok"}, &fakeAdmins{admin: map[string]bool{"operator": true}})
	ctx := asIdentity("operator")

	if _, err := fields.Fields(ctx, "companies"); err != nil {
		t.Fatalf("read: %v", err)
	}
	created := relaticleREST(t, http.StatusCreated, `{"data":{}}`, &calls)
	if _, err := NewCRMFields(created.URL, "crm", &fakeCRMTokens{token: "tok"}, &fakeAdmins{admin: map[string]bool{"operator": true}}).CreateField(ctx, "opportunities", mcp.CRMFieldCreate{Name: " Canale ", Type: "select", Options: []string{" Fiera", "Web "}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := NewCRMFields(created.URL, "crm", &fakeCRMTokens{token: "tok"}, &fakeAdmins{admin: map[string]bool{"operator": true}}).CreateField(ctx, "people", mcp.CRMFieldCreate{Name: "Etichette", Type: "multi-select", Options: []string{"Fiera"}}); err != nil {
		t.Fatalf("create tags: %v", err)
	}
	name, hidden := " Fonte ", false
	if _, err := fields.UpdateField(ctx, "people", "01m95axvhm0h2mwa6pp70xfkh1", mcp.CRMFieldUpdate{Name: &name, Active: &hidden}); err != nil {
		t.Fatalf("update: %v", err)
	}
	euro := "EUR"
	if _, err := fields.UpdateField(ctx, "opportunities", "01m95axvhm0h2mwa6pp70xfkh2", mcp.CRMFieldUpdate{Currency: &euro}); err != nil {
		t.Fatalf("currency: %v", err)
	}
	want := []restCall{
		{http.MethodGet, "/api/v1/aura/fields/company", "Bearer tok", crmRoleAdmin, ""},
		{http.MethodPost, "/api/v1/aura/fields/opportunity", "Bearer tok", crmRoleAdmin, `{"name":"Canale","type":"select","options":["Fiera","Web"]}`},
		{http.MethodPost, "/api/v1/aura/fields/people", "Bearer tok", crmRoleAdmin, `{"name":"Etichette","type":"multi-select","options":["Fiera"]}`},
		{http.MethodPatch, "/api/v1/aura/fields/people/01m95axvhm0h2mwa6pp70xfkh1", "Bearer tok", crmRoleAdmin, `{"name":"Fonte","active":false}`},
		{http.MethodPatch, "/api/v1/aura/fields/opportunity/01m95axvhm0h2mwa6pp70xfkh2", "Bearer tok", crmRoleAdmin, `{"currency":"EUR"}`},
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %+v, want %+v", calls, want)
	}
	for i, call := range calls {
		if call != want[i] {
			t.Fatalf("call %d = %+v, want %+v", i, call, want[i])
		}
	}
}

// Relaticle's refusals come back as answers for the route to word; an unexpected status is an
// error.
func TestCRMFieldsKeepRelaticlesRefusals(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusUnprocessableEntity, http.StatusTooManyRequests} {
		var calls []restCall
		srv := relaticleREST(t, status, `{"message":"no"}`, &calls)
		fields := NewCRMFields(srv.URL, "crm", &fakeCRMTokens{token: "tok"}, nil)
		answer, err := fields.CreateField(asIdentity("carla"), "people", mcp.CRMFieldCreate{Name: "Fonte", Type: "text"})
		if err != nil || answer.Status != status {
			t.Fatalf("%d: %+v %v", status, answer, err)
		}
		if calls[0].role != crmRoleMember {
			t.Fatalf("a member was sent %q", calls[0].role)
		}
	}
	var calls []restCall
	srv := relaticleREST(t, http.StatusNotFound, `{"message":"gone"}`, &calls)
	fields := NewCRMFields(srv.URL, "crm", &fakeCRMTokens{token: "tok"}, nil)
	if _, err := fields.CreateField(asIdentity("carla"), "people", mcp.CRMFieldCreate{Name: "Fonte", Type: "text"}); err == nil {
		t.Fatal("a 404 on create passed as an answer")
	}
	shown := true
	if answer, err := fields.UpdateField(asIdentity("carla"), "people", "01a", mcp.CRMFieldUpdate{Active: &shown}); err != nil || answer.Status != http.StatusNotFound {
		t.Fatalf("a field gone on update: %+v %v", answer, err)
	}
}

// A delete answers 204 with no body, which is an answer, not a CRM that spoke no JSON; a field
// Relaticle will not delete comes back as its 422.
func TestCRMFieldsDeleteThroughTheOverlay(t *testing.T) {
	var calls []restCall
	srv := relaticleREST(t, http.StatusNoContent, ``, &calls)
	fields := NewCRMFields(srv.URL, "crm", &fakeCRMTokens{token: "tok"}, &fakeAdmins{admin: map[string]bool{"operator": true}})
	answer, err := fields.DeleteField(asIdentity("operator"), "companies", "01m95axvhm0h2mwa6pp70xfkh1")
	if err != nil || answer.Status != http.StatusNoContent {
		t.Fatalf("delete: %+v %v", answer, err)
	}
	want := restCall{http.MethodDelete, "/api/v1/aura/fields/company/01m95axvhm0h2mwa6pp70xfkh1", "Bearer tok", crmRoleAdmin, ""}
	if len(calls) != 1 || calls[0] != want {
		t.Fatalf("calls = %+v, want %+v", calls, want)
	}
	refused := relaticleREST(t, http.StatusUnprocessableEntity, `{"message":"no"}`, &calls)
	answer, err = NewCRMFields(refused.URL, "crm", &fakeCRMTokens{token: "tok"}, nil).DeleteField(asIdentity("operator"), "people", "01a")
	if err != nil || answer.Status != http.StatusUnprocessableEntity {
		t.Fatalf("refused: %+v %v", answer, err)
	}
	if _, err := fields.DeleteField(asIdentity("operator"), "people", "../stages"); !errors.Is(err, mcp.ErrCRMBadArgument) {
		t.Fatalf("a path for an id: %v", err)
	}
	if _, err := fields.DeleteField(asIdentity("operator"), "notes", "01a"); !errors.Is(err, mcp.ErrCRMNoRoute) {
		t.Fatalf("an entity without settings: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("%d calls, want the two above", len(calls))
	}
}

func TestCRMFieldsRefuseBeforeTheCall(t *testing.T) {
	var calls []restCall
	srv := relaticleREST(t, http.StatusOK, `{}`, &calls)
	fields := NewCRMFields(srv.URL, "crm", &fakeCRMTokens{token: "tok"}, nil)
	ctx := asIdentity("operator")
	long := string(make([]rune, 256))
	blank := "  "
	for name, tc := range map[string]struct {
		call func() error
		want error
	}{
		"notes have no field settings": {func() error { _, err := fields.Fields(ctx, "notes"); return err }, mcp.ErrCRMNoRoute},
		"a type not offered": {func() error {
			_, err := fields.CreateField(ctx, "people", mcp.CRMFieldCreate{Name: "Fonte", Type: "rich-editor"})
			return err
		}, mcp.ErrCRMBadArgument},
		"a choice without choices": {func() error {
			_, err := fields.CreateField(ctx, "people", mcp.CRMFieldCreate{Name: "Fonte", Type: "select"})
			return err
		}, mcp.ErrCRMBadArgument},
		"tags without choices": {func() error {
			_, err := fields.CreateField(ctx, "people", mcp.CRMFieldCreate{Name: "Etichette", Type: "multi-select"})
			return err
		}, mcp.ErrCRMBadArgument},
		"choices on a text": {func() error {
			_, err := fields.CreateField(ctx, "people", mcp.CRMFieldCreate{Name: "Fonte", Type: "text", Options: []string{"a"}})
			return err
		}, mcp.ErrCRMBadArgument},
		"a blank choice": {func() error {
			_, err := fields.CreateField(ctx, "people", mcp.CRMFieldCreate{Name: "Fonte", Type: "select", Options: []string{"a", " "}})
			return err
		}, mcp.ErrCRMBadArgument},
		"a name too long": {func() error {
			_, err := fields.CreateField(ctx, "people", mcp.CRMFieldCreate{Name: long, Type: "text"})
			return err
		}, mcp.ErrCRMBadArgument},
		"a blank rename": {func() error {
			_, err := fields.UpdateField(ctx, "people", "01a", mcp.CRMFieldUpdate{Name: &blank})
			return err
		}, mcp.ErrCRMBadArgument},
		"nothing to change": {func() error {
			_, err := fields.UpdateField(ctx, "people", "01a", mcp.CRMFieldUpdate{})
			return err
		}, mcp.ErrCRMBadArgument},
		"an id that would leave the path": {func() error {
			shown := true
			_, err := fields.UpdateField(ctx, "people", "../stages", mcp.CRMFieldUpdate{Active: &shown})
			return err
		}, mcp.ErrCRMBadArgument},
	} {
		if err := tc.call(); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if len(calls) != 0 {
		t.Fatalf("a refused change reached the CRM: %+v", calls)
	}
}
