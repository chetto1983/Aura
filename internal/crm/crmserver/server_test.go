//go:build db_integration

package crmserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmserver"
	"github.com/chetto1983/aura/internal/crm/crmtest"
	"github.com/chetto1983/aura/internal/mcpresource"
	"github.com/chetto1983/aura/internal/mcpresource/issuertest"
)

// service is the CRM at an address, with an authorization server of the test's own that signs for
// the people the test meets.
type service struct {
	url string
	// handler is what url serves.
	handler http.Handler
	issuer  *issuertest.Issuer
	// keys is where the service fetches the issuer's key.
	keys   *httptest.Server
	about  map[string]any
	tokens map[string]string
}

func newService(t *testing.T, issuer, audience string) *service {
	t.Helper()
	return &service{
		issuer: issuertest.New(t), tokens: map[string]string{},
		about: map[string]any{"iss": issuer, "aud": audience, "scope": "mcp:tools", "exp": time.Now().Add(time.Hour)},
	}
}

// meet gives a person a token, whom the calls then name by handle.
func (s *service) meet(t *testing.T, handle string, claims map[string]any) {
	t.Helper()
	maps.Copy(claims, s.about)
	s.tokens[handle] = s.issuer.Sign(t, claims)
}

// serve puts the real handler on HTTP, trusting the recorded issuer, with the recorded people met
// under their email.
func serve(t *testing.T, store *crm.Store, recording crmtest.Recording) *service {
	t.Helper()
	cfg := mcpresource.Config{Resource: recording.BaseURL + "/mcp", Scope: "mcp:tools", RequiredClaims: crmserver.RequiredClaims}
	s := newService(t, recording.Issuer, cfg.Resource)
	s.keys = httptest.NewServer(s.issuer)
	t.Cleanup(s.keys.Close)
	cfg.Issuers = []mcpresource.Issuer{{Name: recording.Issuer, JWKSURL: s.keys.URL}}
	s.handler = crmserver.New(store, cfg, mcpresource.NewVerifier(cfg, nil).Verify)
	server := httptest.NewServer(s.handler)
	t.Cleanup(server.Close)
	s.url = server.URL
	for _, person := range recording.People {
		s.meet(t, person.Email, map[string]any{"sub": person.Subject, "email": person.Email, "name": person.Name})
	}
	return s
}

// send makes one request as a person the test has met.
func (s *service) send(method, route string, body []byte, person, role string) (int, []byte, error) {
	return s.sendWith(nil, method, route, body, person, role)
}

// sendWith is send with other headers beside the role.
func (s *service) sendWith(headers map[string]string, method, route string, body []byte, person, role string) (int, []byte, error) {
	token, known := s.tokens[person]
	if !known {
		return 0, nil, fmt.Errorf("the test has not met %s", person)
	}
	request, err := http.NewRequestWithContext(context.Background(), method, s.url+route, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	for name, value := range map[string]string{
		"Authorization": "Bearer " + token, "X-Aura-Identity-Role": role,
		"Accept": "application/json, text/event-stream", "Content-Type": "application/json",
	} {
		request.Header.Set(name, value)
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	answered, err := io.ReadAll(response.Body)
	return response.StatusCode, answered, err
}

// whoAmI calls who-ami-tool and returns the status, the raw body and the account in it, if any.
func (s *service) whoAmI(t *testing.T, person, role string) (int, string, crm.Account) {
	t.Helper()
	status, body, err := s.send(http.MethodPost, "/mcp", []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"who-ami-tool","arguments":{}}}`), person, role)
	if err != nil {
		t.Fatal(err)
	}
	var account crm.Account
	if status == http.StatusOK {
		answered, err := readToolAnswer(body)
		if err != nil {
			t.Fatal(err)
		}
		object, _ := answered.Value.(map[string]any)
		structured, _ := json.Marshal(object["structuredContent"])
		if err := json.Unmarshal(structured, &account); err != nil {
			t.Fatalf("%v: %s", err, body)
		}
	}
	return status, string(body), account
}

func openService(t *testing.T) (*service, crmtest.Recording, func(sql string)) {
	t.Helper()
	recording := crmtest.ReadRecording(t)
	pool := crmtest.Open(t, crmtest.RecordedDatabase(t))
	return serve(t, crm.New(pool, crm.Options{}), recording), recording, func(sql string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
}

func TestEachCallIsSignedIn(t *testing.T) {
	s, recording, _ := openService(t)
	known := recording.People[0].Email
	for role, want := range map[string]string{"admin": "Amministratore", "": "Membro", "owner": "Membro"} {
		if status, body, account := s.whoAmI(t, known, role); status != http.StatusOK || account.Workspace.Role != want || account.User.Email != known {
			t.Errorf("role %q: %d %s", role, status, body)
		}
	}

	s.meet(t, "new", map[string]any{"sub": "new-person", "email": "Nuova@Aura-Misura.test", "name": "Nuova"})
	if status, body, account := s.whoAmI(t, "new", "member"); status != http.StatusOK || account.User.Email != "nuova@aura-misura.test" {
		t.Errorf("a new person: %d %s", status, body)
	}
	s.meet(t, "thief", map[string]any{"sub": "another-person", "email": known, "name": "Ladro"})
	if status, body, _ := s.whoAmI(t, "thief", "admin"); status != http.StatusUnauthorized || strings.Contains(body, known) {
		t.Errorf("somebody new with the email of another: %d %s, want 401 without the email", status, body)
	}
	s.meet(t, "nameless", map[string]any{"sub": "third-person", "email": "terzo@aura-misura.test"})
	s.tokens["nobody"] = ""
	for _, person := range []string{"nameless", "nobody"} {
		if status, body, _ := s.whoAmI(t, person, "admin"); status != http.StatusUnauthorized {
			t.Errorf("%s: %d %s, want 401", person, status, body)
		}
	}
}

// What is wrong with the service is never blamed on the token, nor told to the caller.
func TestFailuresOfTheServiceAre503(t *testing.T) {
	s, recording, change := openService(t)
	known := recording.People[0].Email
	change("ALTER TABLE workspace_user RENAME COLUMN role TO gone")
	status, body, _ := s.whoAmI(t, known, "admin")
	if status != http.StatusServiceUnavailable || strings.Contains(body, "gone") || strings.Contains(body, "role") {
		t.Errorf("a database it cannot read: %d %s", status, body)
	}
	change("ALTER TABLE workspace_user RENAME COLUMN gone TO role")
	if status, body, _ := s.whoAmI(t, known, "admin"); status != http.StatusOK {
		t.Errorf("the database is back: %d %s", status, body)
	}
	change("UPDATE workspaces SET slug = 'other'")
	if status, body, _ := s.whoAmI(t, known, "admin"); status != http.StatusServiceUnavailable {
		t.Errorf("no workspace: %d %s", status, body)
	}

	away, recording, _ := openAway(t)
	if status, body, _ := away.whoAmI(t, recording.People[0].Email, "admin"); status != http.StatusServiceUnavailable {
		t.Errorf("Aura's keys out of reach: %d %s", status, body)
	}
}

func openAway(t *testing.T) (*service, crmtest.Recording, func(string)) {
	t.Helper()
	s, recording, change := openService(t)
	s.keys.Close()
	return s, recording, change
}

func TestAToolThatFailsSaysNothingOfTheDatabase(t *testing.T) {
	recording := crmtest.ReadRecording(t)
	pool := crmtest.Open(t, crmtest.RecordedDatabase(t))
	s := serve(t, crm.New(pool, crm.Options{}), recording)
	if _, err := pool.Exec(t.Context(), "ALTER TABLE workspaces RENAME COLUMN name TO gone"); err != nil {
		t.Fatal(err)
	}
	status, body, _ := s.send(http.MethodPost, "/mcp",
		[]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"who-ami-tool"}}`), recording.People[0].Email, "admin")
	if status != http.StatusOK || !strings.Contains(string(body), `"isError":true`) || !strings.Contains(string(body), "riprova") || strings.Contains(string(body), "SQLSTATE") {
		t.Fatalf("%d %s, want a refusal in our words", status, body)
	}
}

// A note of a megabyte arrives, though JSON writes six bytes for some of its letters, and is read back; one
// that is longer is refused in words, and not at the door.
func TestANoteOfAMegabyteArrives(t *testing.T) {
	s, recording := recordedService(t)
	person := recording.People[0].Email
	line := "<p>Uno &amp; due</p>\n"
	for _, test := range []struct {
		text    string
		refused bool
	}{{strings.Repeat(line, (1<<20)/len(line)), false}, {strings.Repeat(line, (1<<20)/len(line)+1), true}} {
		arguments, err := json.Marshal(map[string]any{"title": "Lunga", "custom_fields": map[string]any{"body": test.text}})
		if err != nil {
			t.Fatal(err)
		}
		refused, said := s.call(t, person, "create-note-tool", string(arguments))
		if refused != test.refused || refused && !strings.Contains(said, "lung") || !refused && strings.Count(said, "Uno") < (1<<20)/len(line) {
			t.Errorf("%d bytes, %d in JSON: refused %t, %.300s", len(test.text), len(arguments), refused, said)
		}
	}
}

// What a tool declares is all that decides whether Aura asks a person before it runs.
func TestToolsDeclareWhatTheyDo(t *testing.T) {
	s, recording, _ := openService(t)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:   s.url + "/mcp",
		HTTPClient: &http.Client{Transport: bearer(s.tokens[recording.People[0].Email])},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil || len(listed.Tools) == 0 {
		t.Fatalf("tools: %v, %v", listed, err)
	}
	// Reads, creates, changes (updates, attaches, detaches) and deletes declare themselves each their way.
	kinds := map[string]int{}
	for _, tool := range listed.Tools {
		verb, _, _ := strings.Cut(tool.Name, "-")
		var reads, idempotent, destructive bool
		switch verb {
		case "create":
		case "update", "attach", "detach":
			verb, idempotent = "change", true
		case "delete":
			destructive = true
		default:
			verb, reads, idempotent = "read", true, true
		}
		kinds[verb]++
		hints := tool.Annotations
		if hints.ReadOnlyHint != reads || hints.IdempotentHint != idempotent || hints.DestructiveHint == nil || *hints.DestructiveHint != destructive ||
			hints.OpenWorldHint == nil || *hints.OpenWorldHint {
			t.Errorf("%s declares %+v", tool.Name, hints)
		}
	}
	if kinds["create"] != 5 || kinds["change"] != 9 || kinds["delete"] != 5 {
		t.Errorf("the tools by what they do: %v", kinds)
	}
}

// bearer is a transport that sends one token.
type bearer string

func (b bearer) RoundTrip(request *http.Request) (*http.Response, error) {
	request = request.Clone(request.Context())
	request.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(request)
}
