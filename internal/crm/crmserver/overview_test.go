//go:build db_integration

package crmserver_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

func TestStagesRouteForAMember(t *testing.T) {
	t.Parallel()
	s, _ := recordedService(t)
	asked := readQuestions(t, filepath.Join(crmtest.Folder(t), "answers"), "overview")["overview/stages-for-a-member"]
	if asked.Role != "member" {
		t.Fatalf("recorded as %q", asked.Role)
	}
	got, err := s.ask(asked)
	if err != nil {
		t.Fatal(err)
	}
	if found := diff(answer{Value: asked.Answer}, got); len(found) > 0 {
		t.Error(found)
	}
}

// structured asks a tool and reads its answer into `into`; a refusal comes back as its words.
func (s *service) structured(t *testing.T, person, role, tool, arguments string, into any) string {
	t.Helper()
	refused, said := s.callAs(t, person, role, tool, arguments)
	if refused {
		return said
	}
	if err := json.Unmarshal([]byte(said), into); err != nil {
		t.Fatalf("%s %s: %v: %s", tool, arguments, err, said)
	}
	return ""
}

// callAs is call in a role of the test's choosing.
func (s *service) callAs(t *testing.T, person, role, tool, arguments string) (bool, string) {
	t.Helper()
	status, body, err := s.send(http.MethodPost, "/mcp", []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+
		tool+`","arguments":`+arguments+`}}`), person, role)
	if err != nil || status != http.StatusOK {
		t.Fatalf("%s: %d %v", tool, status, err)
	}
	answered, err := readToolAnswer(body)
	if err != nil {
		t.Fatal(err)
	}
	return answered.IsError, toolText(t, answered.Value)
}

func TestPipelineDaysAreThePersons(t *testing.T) {
	t.Parallel()
	s, recording := recordedService(t)
	rome := recording.People[1].Email
	questions := readQuestions(t, filepath.Join(crmtest.Folder(t), "answers"), "overview")
	// The two days hold two deals made on the first in UTC, one of them after Rome's midnight.
	for name, want := range map[string]crm.PipelineRow{
		"pipeline-of-a-day-in-rome":        {Label: "Identificazione dei decisori", Amounts: crm.Amounts{Count: 1, TotalAmount: "640"}},
		"pipeline-of-the-next-day-in-rome": {Label: "Proposta di valore", Amounts: crm.Amounts{Count: 1, TotalAmount: "8.05"}},
	} {
		asked := questions["overview/"+name]
		var got crm.Aggregate
		if said := s.structured(t, rome, "admin", asked.Call, string(asked.Arguments), &got); said != "" ||
			!slices.Equal(got.Rows, []crm.PipelineRow{want}) {
			t.Errorf("%s: %q %+v, want %+v alone", name, said, got.Rows, want)
		}
	}
}

func TestHistoryGoesAllTheWayBack(t *testing.T) {
	t.Parallel()
	s, recording := recordedService(t)
	admin := recording.People[0].Email
	history := func(arguments string) crm.ActivityPage {
		t.Helper()
		var page crm.ActivityPage
		if said := s.structured(t, admin, "admin", "list-activity-tool", arguments, &page); said != "" {
			t.Fatalf("%s: %s", arguments, said)
		}
		return page
	}
	month, more, ever := history(`{"days":30}`), history(`{"days":31}`), history(`{"days":100000}`)
	if more.Total < month.Total || *more.Days != 31 || ever.Total <= month.Total {
		t.Errorf("30 days: %d saves; 31: %d; 100000: %d", month.Total, more.Total, ever.Total)
	}
	// The oldest save of one record is older than 30 days, and is answered when no days are asked.
	old := ever.Items[0].Record
	for page := ever; page.NextPage != nil; {
		page = history(`{"days":100000,"page":` + number(*page.NextPage) + `}`)
		old = page.Items[len(page.Items)-1].Record
	}
	arguments := `{"record_type":"` + old.Type + `","record_id":"` + old.ID + `"`
	whole, recent := history(arguments+`}`), history(arguments+`,"days":30}`)
	if whole.Days != nil || whole.Total <= recent.Total {
		t.Errorf("%s: %d saves in all with days %v, %d in 30 days", old.Name, whole.Total, whole.Days, recent.Total)
	}
	// Without a record, 7 days are read.
	if week := history(`{}`); week.Days == nil || *week.Days != 7 {
		t.Errorf("no days asked: %v", week.Days)
	}
}

// Pages of saves of one moment neither repeat one nor lose one.
func TestHistoryPagesLoseNothing(t *testing.T) {
	t.Parallel()
	s, recording := recordedService(t)
	admin := recording.People[0].Email
	seen := map[string]int{}
	total, page := 0, 1
	for {
		var got crm.ActivityPage
		s.structured(t, admin, "admin", "list-activity-tool", `{"days":30,"page":`+number(page)+`}`, &got)
		for _, save := range got.Items {
			written, _ := json.Marshal(save)
			seen[string(written)]++
		}
		total = got.Total
		if got.NextPage == nil {
			break
		}
		page = *got.NextPage
	}
	if len(seen) != total || total < 50 {
		t.Errorf("%d different saves over %d pages, %d in all", len(seen), page, total)
	}
}

func number(n int) string {
	written, _ := json.Marshal(n)
	return string(written)
}

func TestReadsRefuseWithTheirReason(t *testing.T) {
	t.Parallel()
	s, recording := recordedService(t)
	person := recording.People[0].Email
	for _, c := range []struct{ role, tool, arguments, say string }{
		{"admin", "aggregate-opportunities-tool", `{}`, "group_by è obbligatorio"},
		{"admin", "aggregate-opportunities-tool", `{"group_by":"contact"}`, "stage o per company"},
		{"admin", "aggregate-opportunities-tool", `{"group_by":"stage","date_from":"2026-02-30"}`, "YYYY-MM-DD"},
		{"admin", "aggregate-opportunities-tool", `{"group_by":"stage","date_from":"2026-12-02","date_to":"2026-12-01"}`, "date_to"},
		{"member", "list-activity-tool", `{}`, "ruolo"},
		{"member", "list-activity-tool", `{"record_type":"company"}`, "ruolo"},
		{"admin", "list-activity-tool", `{"record_type":"deal"}`, "Tipo di record"},
		{"admin", "list-activity-tool", `{"record_id":"01zzzzzzzzzzzzzzzzzzzzzzzz"}`, "record_type"},
		{"admin", "list-activity-tool", `{"record_type":"company","record_id":"'; DROP"}`, "non trovato"},
		{"admin", "list-activity-tool", `{"record_type":"company","record_id":"01zzzzzzzzzzzzzzzzzzzzzzzz"}`, "Record non trovato."},
		{"admin", "get-people-tool", `{"id":"01zzzzzzzzzzzzzzzzzzzzzzzz"}`, "Persona non trovata o cancellata."},
		{"admin", "list-people-tool", `{"filter":{"company":{"$in":["0f8fad5b-d9cb-469f-a165-70867728950e"]}}}`, "Un valore non è valido: servono id"},
		{"admin", "list-opportunities-tool", `{"filter":{"custom_fields":{"stage":{"$eq":"01zzzzzzzzzzzzzzzzzzzzzzzz"}}}}`, "Una scelta indicata non esiste"},
		{"admin", "list-activity-tool", `{"days":-1}`, "almeno 1"},
		{"admin", "list-activity-tool", `{"days":99999999999999999999}`, "numero intero"},
		{"admin", "list-activity-tool", `{"page":1000001}`, "maggiore"},
		{"admin", "list-activity-tool", `{"record_type":["company"]}`, "stringa"},
	} {
		var into any
		said := s.structured(t, person, c.role, c.tool, c.arguments, &into)
		if !strings.Contains(said, c.say) || strings.Contains(said, "01zzzz") || strings.Contains(said, "0f8fad5b") {
			t.Errorf("%s %s as %s: %q, want %q and no id", c.tool, c.arguments, c.role, said, c.say)
		}
	}
}

func TestRoutesAreBehindTheSignIn(t *testing.T) {
	t.Parallel()
	s, recording := recordedService(t)
	person := recording.People[0].Email
	stages := "/api/v1/aura/stages"
	// A person's token, but for another resource.
	s.tokens["stranger"] = s.issuer.Sign(t, map[string]any{"iss": recording.Issuer, "sub": "nobody", "email": "x@aura-misura.test",
		"name": "X", "aud": "https://elsewhere.test/mcp", "scope": "mcp:tools", "exp": time.Now().Add(time.Hour)})
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.url+stages, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Errorf("no token: %d", response.StatusCode)
	}
	if status, _, err := s.send(http.MethodGet, stages, nil, "stranger", "admin"); err != nil || status != http.StatusUnauthorized {
		t.Errorf("another audience's token: %d %v", status, err)
	}
	for _, c := range []struct{ method, route string }{
		{http.MethodDelete, stages},
		{http.MethodPut, "/api/v1/aura/fields/company"},
		{http.MethodGet, "/api/v1/aura"},
		{http.MethodGet, "/api/v1/aura/fields/note"},
		{http.MethodGet, "/api/v1/aura/fields/company/%27%20OR%201/options"},
	} {
		status, body, err := s.send(c.method, c.route, nil, person, "admin")
		var said struct{ Message string }
		if err != nil || status != http.StatusNotFound || json.Unmarshal(body, &said) != nil || said.Message == "" {
			t.Errorf("%s %s: %d %s %v", c.method, c.route, status, body, err)
		}
	}
}

// A statement Postgres gives up is answered with what to do about it, by a tool and by a route.
func TestAReadThatRunsOutOfTimeSaysToNarrowIt(t *testing.T) {
	recording := crmtest.ReadRecording(t)
	address := crmtest.RecordedDatabase(t)
	pool, err := crmdb.Open(t.Context(), address+"&statement_timeout=1000")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := serve(t, crm.New(pool, crm.Options{Now: func() time.Time { return recording.At }}), recording)
	person := recording.People[0].Email
	if refused, said := s.call(t, person, "get-crm-summary-tool", `{}`); refused {
		t.Fatal(said)
	}
	other := crmtest.Open(t, address)
	held, err := other.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Rollback(t.Context()) })
	if _, err := held.Exec(t.Context(), "LOCK TABLE custom_fields, activity_log IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	const want = "restringi il filtro, la ricerca o i giorni"
	for tool, arguments := range map[string]string{
		"get-crm-summary-tool": `{}`, "aggregate-opportunities-tool": `{"group_by":"stage"}`, "list-activity-tool": `{}`,
		"list-companies-tool": `{}`, "search": `{"query":"acme"}`,
	} {
		if refused, said := s.call(t, person, tool, arguments); !refused || !strings.Contains(said, want) {
			t.Errorf("%s: %t %q", tool, refused, said)
		}
	}
	for _, route := range []string{"/api/v1/aura/stages", "/api/v1/aura/fields/company"} {
		status, body, err := s.send(http.MethodGet, route, nil, person, "admin")
		if err != nil || status != http.StatusUnprocessableEntity || !strings.Contains(string(body), want) {
			t.Errorf("%s: %d %s %v", route, status, body, err)
		}
	}
}
