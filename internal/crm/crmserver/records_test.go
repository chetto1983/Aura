//go:build db_integration

package crmserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

func recordedService(t *testing.T) (*service, crmtest.Recording) {
	t.Helper()
	recording := crmtest.ReadRecording(t)
	pool := crmtest.Open(t, crmtest.RecordedDatabase(t))
	return serve(t, crm.New(pool, crm.Options{Now: func() time.Time { return recording.At }, BaseURL: recording.BaseURL}), recording), recording
}

// namesAt are the names of the object at path in a JSON text, as they are written.
func namesAt(t *testing.T, text string, path ...string) []string {
	t.Helper()
	value := json.RawMessage(text)
	for _, name := range path {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(value, &object); err != nil {
			t.Fatalf("%v: %s", path, value)
		}
		value = object[name]
	}
	decoder := json.NewDecoder(bytes.NewReader(value))
	if _, err := decoder.Token(); err != nil {
		t.Fatalf("%v: %v", path, err)
	}
	var names []string
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			t.Fatal(err)
		}
		var skipped json.RawMessage
		if err := decoder.Decode(&skipped); err != nil {
			t.Fatal(err)
		}
		names = append(names, name.(string))
	}
	return names
}

func toolText(t *testing.T, value any) string {
	t.Helper()
	object, _ := value.(map[string]any)
	blocks, _ := object["content"].([]any)
	if len(blocks) != 1 {
		t.Fatalf("no text in %v", value)
	}
	block, _ := blocks[0].(map[string]any)
	text, _ := block["text"].(string)
	return text
}

// The cockpit shows a schema's custom fields in the order they are written, which the comparison of
// the replay does not see.
func TestSchemaKeepsTheOrderOfTheFields(t *testing.T) {
	t.Parallel()
	s, _ := recordedService(t)
	questions := readQuestions(t, filepath.Join(crmtest.Folder(t), "answers"), "records")
	for _, entity := range crm.Entities() {
		asked := questions["records/schema-"+entity.Type]
		got, err := s.ask(asked)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range [][]string{{"custom_fields"}, {"filterable_fields", "custom_fields"}} {
			want := namesAt(t, toolText(t, asked.Answer), path...)
			if have := namesAt(t, toolText(t, got.Value), path...); !slices.Equal(have, want) {
				t.Errorf("%s %v: %v, want %v", entity.Type, path, have, want)
			}
		}
	}
}

// call asks a tool as the first recorded person and answers whether it refused, with its words.
func (s *service) call(t *testing.T, person, tool, arguments string) (bool, string) {
	t.Helper()
	got, err := s.ask(question{Person: person, Role: "admin", Call: tool, Arguments: json.RawMessage(arguments)})
	if err != nil {
		t.Fatalf("%s %s: %v", tool, arguments, err)
	}
	return got.IsError, toolText(t, got.Value)
}

func TestRecordToolsRefuseInItalian(t *testing.T) {
	t.Parallel()
	s, recording := recordedService(t)
	person := recording.People[0].Email
	for arguments, want := range map[string]string{
		`{"name":"Acme"}`:                            "name non è accettato qui",
		`{"per_page":26}`:                            "Il campo per_page non può essere maggiore di 25.",
		`{"per_page":0}`:                             "almeno 1",
		`{"per_page":2.5}`:                           "numero intero",
		`{"per_page":true}`:                          "numero intero",
		`{"page":99999999999999999999}`:              "numero intero",
		`{"include":"creator"}`:                      "elenco di nomi",
		`{"include":[1]}`:                            "elenco di nomi",
		`{"sort":"-name"}`:                           "oggetto con field e direction",
		`{"sort":{"direction":"asc"}}`:               "manca field",
		`{"sort":{"field":"name","direction":"up"}}`: "asc o desc",
		`{"sort":{"field":"name","order":"desc"}}`:   "order non è accettato in sort. Accettati: direction, field.",
		`{"filter":"name"}`:                          "oggetto di condizioni",
		`{"filter":{"nome":{"$eq":"x"}}}`:            "filter.nome: non è un campo",
		`{"filter":[{"name":{"$eq":"x"}}]}`:          "oggetto di condizioni",
		// The last of two equal names would win, and the other condition be ignored.
		`{"filter":{"name":{"$eq":"x"},"name":{"$eq":"y"}}}`:        "due volte",
		`{"filter":{"name":{"$contains":"x","$contains":"y"}}}`:     "due volte",
		`{"filter":{"$and":[{"name":{"$eq":"x","\u0024eq":"y"}}]}}`: "due volte",
	} {
		if refused, said := s.call(t, person, "list-companies-tool", arguments); !refused || !strings.Contains(said, want) {
			t.Errorf("%s: refused %t, %q, want %q in it", arguments, refused, said, want)
		}
	}
	for _, arguments := range []string{
		`{}`, `{"filter":{}}`, `{"filter":[]}`, `{"filter":null,"sort":null,"include":null,"page":null,"per_page":"25"}`,
	} {
		if refused, said := s.call(t, person, "list-companies-tool", arguments); refused {
			t.Errorf("%s: refused with %q", arguments, said)
		}
	}
	for call, want := range map[[2]string]string{
		{"get-people-tool", `{"id":"01zzzzzzzzzzzzzzzzzzzzzzzz"}`}:             "Persona non trovata",
		{"get-people-tool", `{}`}:                                              "Il campo id è obbligatorio.",
		{"get-people-tool", `{"id":"01zzzzzzzzzzzzzzzzzzzzzzzz","include":1}`}: "elenco di nomi",
		{"get-crm-schema-tool", `{"entity_type":"companies"}`}:                 "Tipo di record sconosciuto",
		// An empty value is not one left out: it would answer more than was asked.
		{"list-activity-tool", `{"record_type":"company","record_id":""}`}:      "Il campo record_id è vuoto",
		{"list-activity-tool", `{"record_type":""}`}:                            "Il campo record_type è vuoto",
		{"aggregate-opportunities-tool", `{"group_by":"stage","date_from":""}`}: "Il campo date_from è vuoto",
		{"aggregate-opportunities-tool", `{"group_by":"stage","date_to":""}`}:   "Il campo date_to è vuoto",
	} {
		if refused, said := s.call(t, person, call[0], call[1]); !refused || !strings.Contains(said, want) {
			t.Errorf("%v: refused %t, %q, want %q in it", call, refused, said, want)
		}
	}
}

// The examples in the tools' descriptions are what a model starts from: each works as it is written.
func TestTheExamplesOfTheToolsWork(t *testing.T) {
	t.Parallel()
	s, recording := recordedService(t)
	person := recording.People[0].Email
	_, body, err := s.send(http.MethodPost, "/mcp", []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`), person, "admin")
	if err != nil {
		t.Fatal(err)
	}
	listed, err := readToolAnswer(body)
	if err != nil {
		t.Fatal(err)
	}
	result, _ := listed.Value.(map[string]any)
	tools, _ := result["tools"].([]any)
	tried := 0
	for _, tool := range tools {
		tool, _ := tool.(map[string]any)
		name, _ := tool["name"].(string)
		said, _ := tool["description"].(string)
		arguments := ""
		if name == "search" || name == "aggregate-opportunities-tool" {
			_, arguments, _ = strings.Cut(said, "Example: ")
		} else if strings.HasPrefix(name, "list-") && name != "list-activity-tool" {
			filter := members(tool["inputSchema"].(map[string]any), "properties")["filter"]
			text, _ := filter["description"].(string)
			_, example, _ := strings.Cut(text, "Example, ")
			_, example, _ = strings.Cut(example, ": ")
			arguments = `{"filter":` + example + `}`
		} else {
			continue
		}
		tried++
		if refused, answered := s.call(t, person, name, arguments); refused {
			t.Errorf("%s with its own example %s: %s", name, arguments, answered)
		}
	}
	if tried != 7 {
		t.Errorf("%d examples tried, want 7", tried)
	}
}

// A failure of the database is logged and not told; a caller who hangs up is neither.
func TestFailuresAreNotTold(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	recording := crmtest.ReadRecording(t)
	pool := crmtest.Open(t, crmtest.RecordedDatabase(t))
	s := serve(t, crm.New(pool, crm.Options{BaseURL: recording.BaseURL}), recording)
	person := recording.People[0].Email
	if refused, said := s.call(t, person, "list-notes-tool", `{}`); refused {
		t.Fatal(said)
	}

	// A request whose context is already over, as when the caller has gone.
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	request := httptest.NewRequestWithContext(gone, http.MethodPost, "/mcp", strings.NewReader(`{}`))
	request.Header.Set("Authorization", "Bearer "+s.tokens[person])
	s.handler.ServeHTTP(httptest.NewRecorder(), request)
	if log.Len() != 0 {
		t.Errorf("a caller who hung up is logged: %s", log.String())
	}

	if _, err := pool.Exec(t.Context(), "ALTER TABLE custom_field_values RENAME TO gone"); err != nil {
		t.Fatal(err)
	}
	refused, said := s.call(t, person, "list-notes-tool", `{}`)
	if !refused || said != failureText {
		t.Errorf("refused %t: %q", refused, said)
	}
	if !strings.Contains(log.String(), "custom_field_values") {
		t.Errorf("the cause is not logged: %s", log.String())
	}
}
