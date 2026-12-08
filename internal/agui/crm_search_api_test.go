package agui

import (
	"net/http"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
)

// Relaticle's search answer, its URLs as CanonicalRecordUrl::build gave them on 2026-12-06: a
// record's page for companies, people and deals, the list's deep link for tasks and notes, and a
// person's or a deal's company as aura.patch adds it (2026-12-08). The
// last three hits are what the cockpit cannot open: an unknown type, no URL, a list without its id.
const crmSearchAnswer = `{"results":[` +
	`{"type":"company","url":"http://127.0.0.1:8098/app/aura/companies/01co","title":"Officine Meccaniche Ferraris","snippet":"Officine Meccaniche Ferraris"},` +
	`{"type":"person","url":"http://127.0.0.1:8098/app/aura/people/01pe","title":"Marco Ferraris","snippet":"Marco Ferraris","subtitle":"Officine Meccaniche Ferraris"},` +
	`{"type":"opportunity","url":"http://127.0.0.1:8098/app/aura/opportunities/01op","title":"Linea di saldatura","snippet":"Linea di saldatura","subtitle":"Officine Meccaniche Ferraris"},` +
	`{"type":"task","url":"http://127.0.0.1:8098/app/aura/tasks?task=01ta","title":"Richiamare","snippet":"Richiamare","subtitle":""},` +
	`{"type":"note","url":"http://127.0.0.1:8098/app/aura/notes?tableAction=edit&tableActionRecord=01no","title":"Visita","snippet":"Visita"},` +
	`{"type":"email","url":"http://127.0.0.1:8098/app/aura/emails/01em","title":"Mail","snippet":"Mail"},` +
	`{"type":"person","url":"","title":"Senza indirizzo","snippet":""},` +
	`{"type":"note","url":"http://127.0.0.1:8098/app/aura/notes","title":"Senza id","snippet":""}` +
	`],"count":8,"truncated":{"company":false,"person":true,"opportunity":false,"task":false,"note":false}}`

func TestCRMSearchAnswersEachHitAsARecordOfTheCockpit(t *testing.T) {
	crm := &stubCRM{payload: mcp.ToolPayload{Text: crmSearchAnswer}}
	rec := crmGet(t, crmServer(crm), "id-1", "/api/crm/search?q=+ferraris+")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	want := `{"results":[` +
		`{"entity":"companies","id":"01co","title":"Officine Meccaniche Ferraris"},` +
		`{"entity":"people","id":"01pe","title":"Marco Ferraris","subtitle":"Officine Meccaniche Ferraris"},` +
		`{"entity":"opportunities","id":"01op","title":"Linea di saldatura","subtitle":"Officine Meccaniche Ferraris"},` +
		`{"entity":"tasks","id":"01ta","title":"Richiamare"},` +
		`{"entity":"notes","id":"01no","title":"Visita"}` +
		`],"truncated":true}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("answer\n got %s\nwant %s", got, want)
	}
	if strings.Contains(rec.Body.String(), "8098") {
		t.Fatal("Relaticle's own address reached the browser")
	}
	if len(crm.calls) != 1 || crm.calls[0].entity != "" || crm.calls[0].verb != mcp.CRMSearch || crm.calls[0].identity != "id-1" ||
		crm.calls[0].args["query"] != "ferraris" || crm.calls[0].args["limit"] != crmSearchLimit {
		t.Fatalf("calls %+v", crm.calls)
	}
}

func TestCRMSearchRefusesABlankOrLongText(t *testing.T) {
	crm := &stubCRM{payload: mcp.ToolPayload{Text: crmSearchAnswer}}
	handler := crmServer(crm)
	for _, target := range []string{"/api/crm/search", "/api/crm/search?q=+++", "/api/crm/search?q=" + strings.Repeat("a", 256)} {
		if rec := crmGet(t, handler, "id-1", target); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", target[:min(len(target), 40)], rec.Code)
		}
	}
	if len(crm.calls) != 0 {
		t.Fatalf("a refused search reached the CRM: %+v", crm.calls)
	}
	if rec := crmGet(t, crmServer(&stubCRM{payload: mcp.ToolPayload{Text: "no"}}), "id-1", "/api/crm/search?q=x"); rec.Code != http.StatusBadGateway {
		t.Fatalf("an unreadable answer: %d, want 502", rec.Code)
	}
}
