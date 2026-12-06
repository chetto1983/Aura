package agui

import (
	"net/http"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
)

// who-ami-tool's answer, its shape as WhoAmiTool::handle builds it (Relaticle 3.14.1).
const crmWhoAmI = `{"user":{"id":"01ca","name":"carla@aura.test","email":"carla@aura.test","timezone":"Europe/Rome"},` +
	`"workspace":{"id":"01ws","name":"aura","role":"Member","capabilities":["read"]},` +
	`"workspace_members":[{"id":"01op","name":"operator@aura.test","email":"operator@aura.test"},` +
	`{"id":"01ca","name":"carla@aura.test","email":"carla@aura.test"}],` +
	`"token_abilities":["read","create","update","delete"]}`

func TestCRMAccountAnswersThePersonAndTheMembers(t *testing.T) {
	crm := &stubCRM{payload: mcp.ToolPayload{Text: crmWhoAmI}}
	rec := crmGet(t, crmServer(crm), "id-1", "/api/crm/account")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	want := `{"members":[{"id":"01op","name":"operator@aura.test"},{"id":"01ca","name":"carla@aura.test"}],` +
		`"user":{"id":"01ca","name":"carla@aura.test","timezone":"Europe/Rome"}}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("answer\n got %s\nwant %s", got, want)
	}
	if len(crm.calls) != 1 || crm.calls[0].entity != "" || crm.calls[0].verb != mcp.CRMAccount || crm.calls[0].identity != "id-1" {
		t.Fatalf("calls %+v", crm.calls)
	}
}

func TestCRMAccountRefusesAnAnswerWithoutAUser(t *testing.T) {
	for _, text := range []string{"no", `{"workspace_members":[]}`} {
		rec := crmGet(t, crmServer(&stubCRM{payload: mcp.ToolPayload{Text: text}}), "id-1", "/api/crm/account")
		if rec.Code != http.StatusBadGateway {
			t.Errorf("%s: %d, want 502", text, rec.Code)
		}
	}
}
