//go:build db_integration

package crmserver_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// Whatever a model or a browser sends in the place of a value, a create answers with a record or with a
// refusal in Italian, never with a failure, and a refusal leaves no row.
func TestCreateTakesAnyShape(t *testing.T) {
	t.Parallel()
	recording := crmtest.ReadRecording(t)
	pool := crmtest.Open(t, crmtest.RecordedDatabase(t))
	s := serve(t, crm.New(pool, crm.Options{}), recording)
	person := recording.People[0].Email
	shapes := []string{
		`null`, `true`, `false`, `0`, `-1`, `1.5`, `1e400`, `99999999999999999999999`, `""`, `" "`, `"x"`, `"\u0000"`, `"\ud800"`, `"01zzzzzzzzzzzzzzzzzzzzzzzz"`,
		`[]`, `[null]`, `[""]`, `[1]`, `["x"]`, `["\u0000"]`, `["01zzzzzzzzzzzzzzzzzzzzzzzz"]`, `[[]]`, `[{}]`, `{}`, `{"a":null}`, `{"a":"x"}`, `{"a":{"b":[]}}`,
		`"` + strings.Repeat("a", 100_000) + `"`, `"` + strings.Repeat("<b>", 5_000) + `"`,
	}
	const count = "SELECT (SELECT count(*) FROM activity_log) + (SELECT count(*) FROM custom_field_values) + (SELECT count(*) FROM custom_field_options)"
	rows := func() (n int) {
		if err := pool.QueryRow(t.Context(), count).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := rows()
	try := func(entity crm.Entity, arguments string) {
		t.Helper()
		refused, said := s.call(t, person, entity.Create, arguments)
		if said == saveFailureText || said == failureText {
			t.Errorf("%s %.200s: %.300s", entity.Create, arguments, said)
		}
		after := rows()
		if refused != (after == before) {
			t.Errorf("%s %.200s refused %t, and there were %d rows, now %d", entity.Create, arguments, refused, before, after)
		}
		before = after
	}
	for _, entity := range crm.Entities() {
		name := entity.Accepted()[0]
		for _, argument := range entity.Accepted() {
			for _, shape := range shapes {
				rest := `,"` + name + `":"Forma"`
				if argument == name {
					rest = ""
				}
				try(entity, `{"`+argument+`":`+shape+rest+`}`)
			}
		}
		fields, err := pool.Query(t.Context(), "SELECT code FROM custom_fields WHERE entity_type = $1 AND active", entity.Type)
		if err != nil {
			t.Fatal(err)
		}
		var codes []string
		for fields.Next() {
			var code string
			if err := fields.Scan(&code); err != nil {
				t.Fatal(err)
			}
			codes = append(codes, code)
		}
		for _, code := range codes {
			for _, shape := range shapes {
				try(entity, fmt.Sprintf(`{"%s":"Forma","custom_fields":{"%s":%s}}`, name, code, shape))
			}
		}
	}
}

func TestCreateRefusesWhatWouldBeIgnored(t *testing.T) {
	t.Parallel()
	s, recording := recordedService(t)
	person := recording.People[0].Email
	for arguments, want := range map[string]string{
		`{"name":"A","company_id":"x"}`:                              "company_id non è accettato qui. Accettati: account_owner_id, custom_fields, name.",
		`{"name":"A","name":"B"}`:                                    "due volte",
		`{"name":"A","custom_fields":{"settore":"a","settore":"b"}}`: "due volte",
		`[]`: "oggetto JSON",
		`{}`: "Nome: è obbligatorio.",
	} {
		if refused, said := s.call(t, person, "create-company-tool", arguments); !refused || !strings.Contains(said, want) {
			t.Errorf("%s: refused %t, %q, want %q in it", arguments, refused, said, want)
		}
	}
}

// Only the headers as Aura's bridge sends them mark a save as the agent's.
func TestOnlyAurasRunIsStamped(t *testing.T) {
	t.Parallel()
	recording := crmtest.ReadRecording(t)
	pool := crmtest.Open(t, crmtest.RecordedDatabase(t))
	s := serve(t, crm.New(pool, crm.Options{}), recording)
	for _, test := range []struct{ run, actor, want string }{
		{"turn-1", "parent", `{"run": "turn-1", "actor": "parent"}`},
		{"turn-1", "worker", `{"run": "turn-1", "actor": "worker"}`},
		{"turn-1", "owner", ""}, {"turn-1", "", ""}, {"", "parent", ""}, {"a b", "parent", ""}, {strings.Repeat("r", 129), "parent", ""},
	} {
		got, err := s.ask(question{Person: recording.People[0].Email, Role: "admin", Call: "create-company-tool", Arguments: json.RawMessage(`{"name":"Timbro"}`),
			Headers: map[string]string{"X-Aura-Actor-Run-Id": test.run, "X-Aura-Actor-Role": test.actor}})
		if err != nil || got.IsError {
			t.Fatal(got, err)
		}
		var stamped string
		if err := pool.QueryRow(t.Context(), "SELECT coalesce((properties::jsonb->'aura')::text, '') FROM activity_log ORDER BY id DESC LIMIT 1").Scan(&stamped); err != nil {
			t.Fatal(err)
		}
		if test.want == "" && stamped != "" || test.want != "" && !sameJSON(t, stamped, test.want) {
			t.Errorf("%q as %q is stamped %s", test.run, test.actor, stamped)
		}
	}
}

func sameJSON(t *testing.T, a, b string) bool {
	t.Helper()
	return a != "" && len(diffValues("", parse(t, a), parse(t, b))) == 0
}

// A save that fails says so in words of its own: to try again blindly could make a second record.
func TestASaveThatFailsSaysToLookFirst(t *testing.T) {
	t.Parallel()
	s, recording, change := openService(t)
	change("ALTER TABLE activity_log RENAME COLUMN batch_uuid TO gone")
	status, body, err := s.send(http.MethodPost, "/mcp",
		[]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create-note-tool","arguments":{"title":"Persa"}}}`), recording.People[0].Email, "admin")
	if err != nil || status != http.StatusOK {
		t.Fatal(status, err)
	}
	got, err := readToolAnswer(body)
	if err != nil || !got.IsError || toolText(t, got.Value) != saveFailureText {
		t.Errorf("%s, %v", body, err)
	}
}
