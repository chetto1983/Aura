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

// A currency field reads compose.yaml's default (Relaticle's own is USD), the list it offers
// leaves out retired currencies and funds, and a retired one the field already holds stays offered
// so the cockpit's select can show it. A code Relaticle does not know is refused, nothing written.
func testLiveCRMFieldCurrency(t *testing.T, tokens *LiveMCPTokenIssuer, crm *pgxpool.Pool) {
	adminToken := newLiveCRMPerson("admin", "Misura Admin").token(t, tokens)
	status, body := liveCRMREST(t, http.MethodPost, "aura/fields/opportunity", adminToken, "admin",
		map[string]any{"name": "Valore " + uuid.NewString()[:8] + " [aura-misura]", "type": "currency"})
	if status != http.StatusCreated {
		t.Fatalf("the administrator could not add a currency field: %d %s", status, body)
	}
	var field struct {
		Data struct{ ID, Currency string } `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &field); err != nil || field.Data.ID == "" {
		t.Fatalf("no field in %s (%v)", body, err)
	}
	t.Cleanup(func() { dropLiveCRMField(t, crm, field.Data.ID) })
	if field.Data.Currency != "EUR" {
		t.Fatalf("a new currency field reads %q, not compose.yaml's EUR", field.Data.Currency)
	}

	offered := func() (map[string]bool, string) {
		t.Helper()
		status, body := liveCRMREST(t, http.MethodGet, "aura/fields/opportunity", adminToken, "admin", nil)
		if status != http.StatusOK {
			t.Fatalf("list: %d %s", status, body)
		}
		var list struct {
			Data struct {
				Fields     []struct{ ID, Currency string } `json:"fields"`
				Currencies []struct{ Code string }         `json:"currencies"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &list); err != nil {
			t.Fatalf("list %s: %v", body, err)
		}
		codes := map[string]bool{}
		for _, currency := range list.Data.Currencies {
			codes[currency.Code] = true
		}
		for _, listed := range list.Data.Fields {
			if listed.ID == field.Data.ID {
				return codes, listed.Currency
			}
		}
		t.Fatalf("the field is not listed: %s", body)
		return nil, ""
	}
	setCurrency := func(code string, want int) {
		t.Helper()
		route := "aura/fields/opportunity/" + field.Data.ID
		if status, body := liveCRMREST(t, http.MethodPatch, route, adminToken, "admin", map[string]any{"currency": code}); status != want {
			t.Fatalf("currency %s: %d %s, want %d", code, status, body, want)
		}
	}

	codes, _ := offered()
	if !codes["EUR"] || !codes["USD"] || codes["SUR"] || codes["CLF"] {
		t.Fatalf("the offered currencies: EUR %v USD %v SUR %v CLF %v", codes["EUR"], codes["USD"], codes["SUR"], codes["CLF"])
	}
	setCurrency("SUR", http.StatusOK)
	if codes, held := offered(); held != "SUR" || !codes["SUR"] {
		t.Fatalf("a field holding SUR reads %q, SUR offered %v", held, codes["SUR"])
	}
	setCurrency("XXZ", http.StatusUnprocessableEntity)
	setCurrency("USD", http.StatusOK)
	if codes, held := offered(); held != "USD" || codes["SUR"] {
		t.Fatalf("back on USD the field reads %q, SUR still offered %v", held, codes["SUR"])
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
