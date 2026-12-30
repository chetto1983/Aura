//go:build db_integration

package crmserver_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// post sends a body as it is to a REST route, and answers the status, the headers and what was said.
func (s *service) post(t *testing.T, person, route, body string) (int, http.Header, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+route, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+s.tokens[person])
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Aura-Identity-Role", "admin") // as every other call of these tests, or the person's role changes
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Error(err)
		return 0, nil, ""
	}
	defer func() { _ = response.Body.Close() }()
	said, err := io.ReadAll(response.Body)
	if err != nil {
		t.Error(err)
	}
	return response.StatusCode, response.Header, string(said)
}

// matched is a row as Aura's import sends it: matched on the value, its lists added to those there are.
func matched(table, value, rest string) string {
	field := map[string]string{"people": "emails", "companies": "domains"}[table]
	written, _ := json.Marshal(value)
	return `{"match":{"field":"` + field + `","value":` + string(written) + `},"merge":true,` + rest + `}`
}

// row sends one row of an import.
func (c changing) row(table, value, rest string) (int, string) {
	c.t.Helper()
	status, _, said := c.post(c.t, c.person, "/api/v1/"+table+"/upsert", matched(table, value, rest))
	return status, said
}

// saved sends a row that must be answered so, and answers the record's id.
func (c changing) saved(want int, table, value, rest string) string {
	c.t.Helper()
	status, said := c.row(table, value, rest)
	var answered struct {
		Data struct{ ID string } `json:"data"`
	}
	if status != want || json.Unmarshal([]byte(said), &answered) != nil || answered.Data.ID == "" {
		c.t.Fatalf("%s %s: %d %s, want %d", table, value, status, said, want)
	}
	return answered.Data.ID
}

// An address is one person's however it is written: found by an import, refused to a create, and kept as it
// was written first.
func TestEmailWithoutCase(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	id := c.saved(http.StatusCreated, "people", "Anna@X.example", `"name":"Anna",`+emails("Anna@X.example"))
	for _, written := range []string{"anna@x.example", " ANNA@x.example ", "\u200banna@x.example", "anna@x.example\u00a0", "\ufeffAnna@X.example"} {
		if again := c.saved(http.StatusOK, "people", written, `"name":"Anna",`+emails(written)); again != id {
			t.Errorf("%q is %s, not %s", written, again, id)
		}
	}
	c.refused("create-people-tool", `{"name":"Altra Anna",`+emails("anna@x.EXAMPLE")+`}`, "è già di Anna.")
	c.refused("create-people-tool", `{"name":"Altra Anna",`+emails("anna@\u200bx.example")+`}`, "è già di Anna.")
	if kept := c.one(`SELECT json_value::text FROM custom_field_values WHERE entity_id = $1 AND json_value::text ILIKE '%anna%'`, id); kept != `["Anna@X.example"]` {
		t.Errorf("kept as %s", kept)
	}
	if lines := c.one(`SELECT string_agg(event, ' ' ORDER BY id) FROM activity_log WHERE subject_id = $1`, id); lines != "created custom_field_changes" {
		t.Errorf("the history: %s", lines)
	}
}

// Two people who had one address before the rule: the import asks, says who they are by name and gives their
// ids apart, the older first. A deleted one is not asked about.
func TestOldDuplicatesAsk(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	var ids []string
	for i, address := range []string{"Anna@doppia.example", "anna@DOPPIA.example", "ANNA@doppia.example"} {
		id := c.made("create-people-tool", fmt.Sprintf(`{"name":"Doppia %d",%s}`, i, emails(fmt.Sprintf("d%d@doppia.example", i))))
		c.run(`UPDATE custom_field_values SET json_value = json_build_array($2::text) WHERE entity_id = $1 AND json_value::text LIKE '%@doppia.example%'`, id, address)
		// The first made is the youngest, so that the order is theirs and not that of the ids.
		c.run(fmt.Sprintf(`UPDATE people SET created_at = created_at - interval '%d days' WHERE id = $1`, i), id)
		ids = append([]string{id}, ids...)
	}
	c.ok("delete-people-tool", `{"id":"`+ids[1]+`"}`)
	before := crmtest.Rows(t, c.pool)
	for _, rest := range []string{`"name":"Doppia"`, `"name":"Doppia",` + emails("anna@doppia.example", "nuova@doppia.example")} {
		status, said := c.row("people", "anna@Doppia.example", rest)
		var asked struct {
			Message string
			Matches []string
		}
		if err := json.Unmarshal([]byte(said), &asked); err != nil || status != http.StatusConflict || !slices.Equal(asked.Matches, []string{ids[0], ids[2]}) {
			t.Fatalf("%d %s, want %v", status, said, ids)
		}
		if asked.Message != "Email: anna@Doppia.example è di più record: Doppia 2, Doppia 0. Lascialo a uno solo, poi riprova." {
			t.Errorf("said %q", asked.Message)
		}
	}
	c.untouched(before, "a question")
	c.ok("delete-people-tool", `{"id":"`+ids[2]+`"}`)
	c.saved(http.StatusOK, "people", "anna@doppia.example", `"name":"Doppia"`)
}

// The same row sent again changes no row of any table, whatever is in it; nor does it when what it says was
// kept by an old installation in a form of its own.
func TestTheSameRowTwice(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	company := c.made("create-company-tool", `{"name":"Datore"}`)
	for _, row := range []struct{ table, value, rest string }{
		{"people", "tutto@due-volte.example", `"name":" Tutto ","company_id":"` + company + `","custom_fields":{"emails":["tutto@due-volte.example","Seconda@due-volte.example"],
			"phone_number":["+39 02 7654321"],"job_title":" Capo ","compleanno":"1991-02-03","linkedin":["https://linkedin.example/in/Tutto?a=1&b=2"]}`},
		{"people", "fuori@due-volte.example", `"name":"Fuori lista",` + emails("altro@due-volte.example")},
		{"people", "sola@due-volte.example", `"name":"Sola chiave"`},
		{"companies", "https://www.Due-Volte.example/chi", `"name":"Due Volte Srl","custom_fields":{"domains":["due-volte.example","b.due-volte.example"],"dipendenti":"43",
			"fatturato":1500.50,"etichette":["mai vista"," VIP "],"certificazioni":["ISO 9001"],"zona":"sud","icp":true,"indirizzo":"","cliente_dal":null,"profilo":"Riga **una** \"x\" & <b>"}`},
	} {
		id := c.saved(http.StatusCreated, row.table, row.value, row.rest)
		before := crmtest.Rows(t, c.pool)
		if again := c.saved(http.StatusOK, row.table, row.value, row.rest); again != id {
			t.Errorf("%s is %s, then %s", row.value, id, again)
		}
		c.untouched(before, row.value+" is sent again")
	}
	company = c.one(`SELECT id FROM companies WHERE name = 'Due Volte Srl'`)
	c.saved(http.StatusOK, "companies", "due-volte.example", `"name":"Due Volte Srl","custom_fields":{"profilo":"<p>Ciao</p>"}`)
	c.run(`UPDATE custom_field_values SET text_value = '<div>Ciao</div>' WHERE entity_id = $1 AND text_value = '<p>Ciao</p>'`, company)
	before := crmtest.Rows(t, c.pool)
	c.saved(http.StatusOK, "companies", "due-volte.example", `"name":"Due Volte Srl","custom_fields":{"profilo":"<p>Ciao</p>"}`)
	c.untouched(before, "a text in the older form is sent again")
}

// The value a row was matched on is always kept, whether the lists are added to or replaced, and a list the
// file does not name is left alone.
func TestTheMatchedValueIsAlwaysKept(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	id := c.made("create-people-tool", `{"name":"Tiene",`+emails("a@tiene.example", "b@tiene.example")+`}`)
	kept := func() string {
		return c.one(`SELECT json_value::text FROM custom_field_values WHERE entity_id = $1 AND json_value::text LIKE '%tiene.example%'`, id)
	}
	for _, step := range []struct{ rest, want string }{
		{`"name":"Tiene"`, `["a@tiene.example","b@tiene.example"]`},
		{`"merge":false,"name":"Tiene"`, `["a@tiene.example","b@tiene.example"]`},
		{`"merge":true,"name":"Tiene","custom_fields":{"emails":null}`, `["a@tiene.example","b@tiene.example"]`},
		{`"merge":true,"name":"Tiene","custom_fields":{"emails":[]}`, `["a@tiene.example","b@tiene.example"]`},
		{`"merge":true,"name":"Tiene",` + emails("c@tiene.example", "B@tiene.example"), `["a@tiene.example","b@tiene.example","c@tiene.example"]`},
		{`"merge":false,"name":"Tiene",` + emails("d@tiene.example"), `["d@tiene.example","B@tiene.example"]`},
		{`"name":"Tiene","custom_fields":{"emails":[]}`, `["B@tiene.example"]`},
	} {
		status, _, said := c.post(t, c.person, "/api/v1/people/upsert", `{"match":{"field":"emails","value":"B@tiene.example"},`+step.rest+`}`)
		if got := kept(); status != http.StatusOK || got != step.want {
			t.Errorf("%s: %d, keeps %s, want %s; %.200s", step.rest, status, got, step.want, said)
		}
	}
}

// A merge may go past what the field takes, in one row too; what a file itself lists may not.
func TestAMergeGoesPastTheLimit(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	list := func(from, to int) string {
		var all []string
		for n := from; n <= to; n++ {
			all = append(all, fmt.Sprintf("m%d@oltre.example", n))
		}
		return `"name":"Oltre",` + emails(all...)
	}
	id := c.saved(http.StatusCreated, "people", "m0@oltre.example", list(1, 5))
	if got := c.saved(http.StatusOK, "people", "m0@oltre.example", list(4, 8)); got != id {
		t.Errorf("%s and %s are one person", id, got)
	}
	if status, said := c.row("people", "m9@oltre.example", list(11, 16)); status != http.StatusUnprocessableEntity || !strings.Contains(said, "Email: prende al massimo") {
		t.Errorf("six in one row: %d %s", status, said)
	}
	if kept := c.one(`SELECT json_array_length(json_value)::text FROM custom_field_values WHERE entity_id = $1 AND json_value::text LIKE '%oltre%'`, id); kept != "9" {
		t.Errorf("%s are kept, want 9", kept)
	}
}

// A tag that a record holds and that is no option, as some older rows do, stays as it is when a row adds
// another.
func TestAMergeLeavesTheTagsThereAre(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	id := c.saved(http.StatusCreated, "companies", "tag.example", `"name":"Tag Srl","custom_fields":{"etichette":["Cliente"]}`)
	c.run(`UPDATE custom_field_values SET json_value = '["Cliente", 12, "VIP"]' WHERE entity_id = $1 AND json_value::text = '["Cliente"]'`, id)
	c.saved(http.StatusOK, "companies", "tag.example", `"name":"Tag Srl","custom_fields":{"etichette":["vip","inedita"]}`)
	got := c.one(`SELECT json_value::text || ' ' || (SELECT count(*) FROM custom_field_options WHERE name IN ('12', 'inedita')) FROM custom_field_values
		WHERE entity_id = $1 AND json_value::text LIKE '%Cliente%'`, id)
	if got != `["Cliente","12","VIP","inedita"] 1` {
		t.Errorf("%s", got)
	}
}

// Who saved a row is in the record and in its history: the route is `api`, and no run of the agent's is on
// it unless Aura says so.
func TestARowIsFromTheAPI(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	id := c.saved(http.StatusCreated, "people", "origine@importata.example", `"name":"Origine"`)
	c.saved(http.StatusOK, "people", "origine@importata.example", `"name":"Origine due"`)
	got := c.one(`SELECT p.creation_source || ' ' || (SELECT string_agg(l.event || ':' || (l.properties::jsonb->>'source') || ':' || coalesce(l.properties::jsonb->>'aura', '-'), ' ' ORDER BY l.id)
		FROM activity_log l WHERE l.subject_id = p.id) FROM people p WHERE p.id = $1`, id)
	if got != "api created:api:- custom_field_changes:api:- updated:api:-" {
		t.Errorf("%s", got)
	}
	if by := c.one(`SELECT u.email FROM people p JOIN users u ON u.id = p.creator_id WHERE p.id = $1`, id); by != c.person {
		t.Errorf("made by %s, not %s", by, c.person)
	}
}

// Everything that is no row is refused in Italian, changes nothing, and never fails.
func TestUpsertRefusesWhatIsNoRow(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	gone := c.made("create-company-tool", `{"name":"Sparita"}`)
	c.ok("delete-company-tool", `{"id":"`+gone+`"}`)
	c.made("create-people-tool", `{"name":"Di altri",`+emails("di-altri@importata.example")+`}`)
	before := crmtest.Rows(t, c.pool)
	many := make([]string, 300)
	for i := range many {
		many[i] = fmt.Sprintf("n%d@molte.example", i)
	}
	whole := matched("people", "a@b.example", `"name":"A"`)
	for _, test := range []struct{ route, body, want string }{
		{"people", ``, "match"},
		{"people", `non è JSON`, "oggetto JSON"},
		{"people", whole[:len(whole)-4], "oggetto JSON"},
		{"people", whole + whole, "oggetto JSON"},
		{"people", `null`, "match"},
		{"people", `[]`, "oggetto JSON"},
		{"people", `{"match":{"field":"emails","value":"a@b.example"},"name":"A","name":"B"}`, "due volte"},
		{"people", `{"name":"A"}`, "match"},
		{"people", `{"match":"a@b.example","name":"A"}`, "match"},
		{"people", `{"match":{"field":"phone_number","value":"+3902123456"},"name":"A"}`, "emails"},
		{"people", `{"match":{"field":"emails","value":"a@b.example","other":1},"name":"A"}`, "other non è accettato in match"},
		{"people", `{"match":{"field":"emails","value":7},"name":"A"}`, "value"},
		{"people", `{"match":{"field":"emails","value":"  "},"name":"A"}`, "Email: "},
		{"people", `{"match":{"field":"emails","value":"a@b.example"},"merge":"true","name":"A"}`, "merge"},
		{"people", matched("people", "non un indirizzo", `"custom_fields":{"compleanno":"31/12/1980"}`), "Nome: è obbligatorio. Email: \\\"non un indirizzo\\\" non è un indirizzo email, come anna@acme.com. Compleanno: "},
		{"people", matched("people", "a@b.example", `"name":"A","fax":1`), "fax non è accettato qui. Accettati: company_id, custom_fields, match, merge, name."},
		{"people", matched("people", "a@b.example", `"name":"A","company_id":"`+gone+`"`), "Azienda: non esiste"},
		{"people", matched("people", "a@b.example", `"name":"A",`+emails("di-altri@importata.example")), "è già di Di altri."},
		{"people", matched("people", "a@b.example", `"name":"A",`+emails(many...)), "200"},
		{"people", matched("people", "di-altri@importata.example", `"name":"  "`), "Nome: è obbligatorio."},
		{"companies", matched("companies", "b.example", `"name":"B","account_owner_id":null`), "account_owner_id non è accettato qui. Accettati: custom_fields, match, merge, name."},
		{"companies", matched("companies", "localhost", `"name":"B"`), "Domini: \\\"localhost\\\" non è un dominio"},
		{"companies", matched("companies", "mario@nuova-posta.example", `"name":"B"`), "Domini: \\\"mario@nuova-posta.example\\\" non è un dominio"},
	} {
		status, _, said := c.post(t, c.person, "/api/v1/"+test.route+"/upsert", test.body)
		if status != http.StatusUnprocessableEntity || !strings.HasPrefix(said, `{"message":"`) || !strings.Contains(said, test.want) || strings.Contains(said, gone) {
			t.Errorf("%.200s: %d %.400s, want %q", test.body, status, said, test.want)
		}
	}
	for _, table := range []string{"tasks", "notes", "opportunities", "users"} {
		if status, _, said := c.post(t, c.person, "/api/v1/"+table+"/upsert", whole); status != http.StatusNotFound {
			t.Errorf("%s: %d %s", table, status, said)
		}
	}
	c.untouched(before, "what is no row")
}

// A field hidden, deleted or no longer unique cannot say whose a row is, and nothing is guessed.
func TestUpsertNeedsAUniqueField(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	for _, change := range []string{
		`UPDATE custom_fields SET settings = (settings::jsonb || '{"unique_per_entity_type":false}')::json WHERE entity_type = 'people' AND code = 'emails'`,
		`UPDATE custom_fields SET active = false WHERE entity_type = 'people' AND code = 'emails'`,
	} {
		c.run(change)
		before := crmtest.Rows(t, c.pool)
		if status, said := c.row("people", "a@b.example", `"name":"A"`); status != http.StatusUnprocessableEntity || !strings.Contains(said, "emails") {
			t.Errorf("%d %s", status, said)
		}
		c.untouched(before, "a row without its field")
	}
}

// Another workspace's person is not found by their address, and its company is not one to work for.
func TestUpsertSeesItsOwnWorkspaceAlone(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	const other = "01zzzzzzzzzzzzzzzzzzzzzzz1"
	c.run(`INSERT INTO workspaces SELECT (jsonb_populate_record(w, '{"id":"` + other + `","slug":"altro"}')).* FROM workspaces w`)
	theirs := c.made("create-people-tool", `{"name":"Loro",`+emails("loro@importata.example")+`}`)
	company := c.made("create-company-tool", `{"name":"Loro Srl"}`)
	c.run("UPDATE people SET workspace_id = $1 WHERE id = $2", other, theirs)
	c.run("UPDATE custom_field_values SET tenant_id = $1 WHERE entity_id = $2", other, theirs)
	c.run("UPDATE companies SET workspace_id = $1 WHERE id = $2", other, company)
	if id := c.saved(http.StatusCreated, "people", "loro@importata.example", `"name":"Nostra"`); id == theirs {
		t.Error("another workspace's person was found")
	}
	if status, said := c.row("people", "loro@importata.example", `"name":"Nostra","company_id":"`+company+`"`); status != http.StatusUnprocessableEntity || !strings.Contains(said, "Azienda: non esiste") {
		t.Errorf("%d %s", status, said)
	}

	// Nor does a key for another service open this one.
	stranger := newService(t, crmtest.ReadRecording(t).Issuer, "http://altrove.test/mcp")
	stranger.issuer = c.issuer
	stranger.meet(t, "altri", map[string]any{"sub": "x", "email": c.person, "name": "X"})
	c.tokens["altri"] = stranger.tokens["altri"]
	if status, _, said := c.post(t, "altri", "/api/v1/people/upsert", matched("people", "a@b.example", `"name":"A"`)); status != http.StatusUnauthorized {
		t.Errorf("a key for another service: %d %s", status, said)
	}
}

// A body that stops halfway is no row.
func TestARowCutHalfwayIsNotSaved(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	before := crmtest.Rows(t, c.pool)
	conn, err := net.Dial("tcp", strings.TrimPrefix(c.url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	whole := matched("people", "tagliata@importata.example", `"name":"Tagliata"`)
	fmt.Fprintf(conn, "POST /api/v1/people/upsert HTTP/1.1\r\nHost: crm\r\nAuthorization: Bearer %s\r\nContent-Length: %d\r\n\r\n%s", c.tokens[c.person], len(whole)+20, whole)
	if err := conn.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if response, err := http.ReadResponse(bufio.NewReader(conn), nil); err == nil {
		_ = response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("answered %d", response.StatusCode)
		}
	}
	c.untouched(before, "half a row")
}

// Whatever a file holds in the place of a value, a row is saved or refused in Italian, and a refusal leaves
// every table as it was.
func TestUpsertTakesAnyShape(t *testing.T) {
	t.Parallel()
	c := newChanging(t)
	shapes := []string{
		`null`, `true`, `0`, `1.5`, `1e400`, `""`, `" "`, `"x"`, `"\u0000"`, `"\ud800"`, `[]`, `[null]`, `[""]`, `[" "]`, `[1]`, `["x"]`, `["\u0000"]`, `[[]]`, `{}`,
		`{"a":{"b":[]}}`, `"` + strings.Repeat("a", 100_000) + `"`,
	}
	before := crmtest.Rows(t, c.pool)
	try := func(table, value, rest string) {
		t.Helper()
		status, said := c.row(table, value, rest)
		switch status {
		case http.StatusOK, http.StatusCreated:
			before = crmtest.Rows(t, c.pool)
		case http.StatusUnprocessableEntity:
			c.untouched(before, rest+" is refused")
		default:
			t.Errorf("%s %.200s: %d %.300s", table, rest, status, said)
		}
	}
	for _, entity := range crm.Entities() {
		if entity.Match() == "" {
			continue
		}
		value := map[string]string{"people": "forma@importata.example", "companies": "forma.example"}[entity.Table]
		for _, shape := range shapes {
			try(entity.Table, value, `"name":`+shape)
			try(entity.Table, value, `"name":"Forma","company_id":`+shape)
			try(entity.Table, value, `"name":"Forma","custom_fields":`+shape)
			for code := range strings.FieldsSeq(c.one("SELECT string_agg(code, ' ') FROM custom_fields WHERE entity_type = $1 AND active", entity.Type)) {
				try(entity.Table, value, `"name":"Forma","custom_fields":{"`+code+`":`+shape+`}`)
			}
		}
	}
}
