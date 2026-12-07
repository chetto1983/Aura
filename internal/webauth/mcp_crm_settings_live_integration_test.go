//go:build mcp_live_integration

package webauth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

const liveCRMAPI = "http://127.0.0.1:8098/api/v1/"

// liveCRMREST calls one of the overlay's REST routes as Aura's daemon does
// (internal/agent/mcptools/crm_rest.go): the person's token and the role header.
func liveCRMREST(t *testing.T, method, route, token, role string, payload any) (int, string) {
	t.Helper()
	var body bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&body).Encode(payload); err != nil {
			t.Fatal(err)
		}
	}
	request, err := http.NewRequestWithContext(t.Context(), method, liveCRMAPI+route, &body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Aura-Identity-Role", role)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, route, err)
	}
	defer response.Body.Close()
	return response.StatusCode, readLiveBody(response.Body)
}

// An administrator adds a company field, a member fills it, and hiding it keeps every list
// readable and the value kept for when it is shown again. Deleted, it must be hidden first, and
// its values go with it. Relaticle 3.14.1 failed the whole list
// on a hidden field's value (MediaLookup::prime; prd.md §13, 2026-12-06). Aura patched it, and
// 3.14.2 carries the same fix upstream (fb73233), so this test now guards upstream's.
func testLiveCRMFieldSettings(t *testing.T, tokens *LiveMCPTokenIssuer, crm *pgxpool.Pool, member liveCRMPerson) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	admin := newLiveCRMPerson("admin", "Misura Admin")
	adminToken, memberToken := admin.token(t, tokens), member.token(t, tokens)
	name := "Canale " + uuid.NewString()[:8] + " [aura-misura]"
	newField := map[string]any{"name": name, "type": "text"}

	if status, body := liveCRMREST(t, http.MethodPost, "aura/fields/company", memberToken, "member", newField); status != http.StatusForbidden {
		t.Fatalf("a member added a field: %d %s", status, body)
	}
	status, body := liveCRMREST(t, http.MethodPost, "aura/fields/company", adminToken, "admin", newField)
	if status != http.StatusCreated {
		t.Fatalf("the administrator could not add a field: %d %s", status, body)
	}
	var field struct {
		Data struct{ ID, Code string } `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &field); err != nil || field.Data.ID == "" {
		t.Fatalf("no field in %s (%v)", body, err)
	}
	t.Cleanup(func() { dropLiveCRMField(t, crm, field.Data.ID) })

	session := member.session(t, tokens)
	companyID := liveCRMRecordID(t, callLiveToolText(t, ctx, session, "create-company-tool",
		map[string]any{"name": name, "custom_fields": map[string]any{field.Data.Code: "Fiera"}}))
	t.Cleanup(func() {
		callLiveToolText(t, context.Background(), session, "delete-company-tool", map[string]any{"id": companyID})
	})

	setActive := func(active bool) {
		t.Helper()
		route := "aura/fields/company/" + field.Data.ID
		if status, body := liveCRMREST(t, http.MethodPatch, route, adminToken, "admin", map[string]any{"active": active}); status != http.StatusOK {
			t.Fatalf("active=%v: %d %s", active, status, body)
		}
	}
	setActive(false)
	listed := callLiveToolText(t, ctx, session, "list-companies-tool", map[string]any{"filter": map[string]any{"name": map[string]any{"$contains": name}}})
	if !strings.Contains(listed, companyID) || strings.Contains(listed, field.Data.Code) {
		t.Fatalf("the list with the field hidden: %s", listed)
	}
	setActive(true)
	if shown := callLiveToolText(t, ctx, session, "get-company-tool", map[string]any{"id": companyID}); !strings.Contains(shown, `"Fiera"`) {
		t.Fatalf("the value did not come back with the field: %s", shown)
	}

	route := "aura/fields/company/" + field.Data.ID
	if status, body := liveCRMREST(t, http.MethodDelete, route, memberToken, "member", nil); status != http.StatusForbidden {
		t.Fatalf("a member deleted a field: %d %s", status, body)
	}
	if status, body := liveCRMREST(t, http.MethodDelete, route, adminToken, "admin", nil); status != http.StatusUnprocessableEntity {
		t.Fatalf("a shown field holding a value was deleted: %d %s", status, body)
	}
	setActive(false)
	if status, body := liveCRMREST(t, http.MethodDelete, route, adminToken, "admin", nil); status != http.StatusNoContent {
		t.Fatalf("the hidden field was not deleted: %d %s", status, body)
	}
	var values int
	if err := crm.QueryRow(ctx, "SELECT count(*) FROM custom_field_values WHERE custom_field_id = $1", field.Data.ID).Scan(&values); err != nil || values != 0 {
		t.Fatalf("the deleted field left %d values (%v)", values, err)
	}
}

// dropLiveCRMField removes a field the run added, with its values, when the run stops before
// deleting it through the overlay.
func dropLiveCRMField(t *testing.T, crm *pgxpool.Pool, id string) {
	for _, statement := range []string{
		"DELETE FROM custom_field_values WHERE custom_field_id = $1",
		"DELETE FROM custom_field_options WHERE custom_field_id = $1",
		"DELETE FROM custom_fields WHERE id = $1",
	} {
		if _, err := crm.Exec(context.Background(), statement, id); err != nil {
			t.Errorf("drop field %s: %v", id, err)
		}
	}
}
