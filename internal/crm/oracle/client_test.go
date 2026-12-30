//go:build crm_oracle

package oracle

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/crm/crmtest"
	"github.com/chetto1983/aura/internal/objectstore"
)

// callsPerMinute stays under the 120 a minute Relaticle allows one person: past it, it answers 429.
const callsPerMinute = 100

// person is one identity of Aura. Its role is the same for the whole recording: Relaticle writes it
// down at every call, and rows.sql is one moment.
type person struct {
	Subject string `json:"subject"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Role    string `json:"role"`
	// Timezone is what the recorder gives the person in the database; empty is none, read as UTC.
	Timezone string `json:"timezone"`
}

// reply is one answer of Relaticle, whole. Answer is what goes in the file: a tool's result without
// isError, the JSON-RPC error when there is no result, or a route's status and body.
type reply struct {
	IsError bool
	Answer  map[string]any
}

type client struct {
	base   string
	issuer *issuer
	http   *http.Client
	calls  map[string][]time.Time
	tokens map[string]string
	// bucket is where Relaticle keeps the files.
	bucket objectstore.Store
}

func newClient(base string, issuer *issuer) *client {
	return &client{
		base: base, issuer: issuer, http: &http.Client{Timeout: time.Minute},
		calls: map[string][]time.Time{}, tokens: map[string]string{},
	}
}

func (c *client) tool(t *testing.T, p person, name string, args map[string]any, headers map[string]string) reply {
	t.Helper()
	status, raw := c.send(t, p, http.MethodPost, "/mcp", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	}, headers)
	envelope, ok := decode(t, raw).(map[string]any)
	if !ok {
		t.Fatalf("%s answered %d without a JSON object: %s", name, status, raw)
	}
	if result, ok := envelope["result"].(map[string]any); ok && status == http.StatusOK {
		failed, _ := result["isError"].(bool)
		delete(result, "isError")
		return reply{IsError: failed, Answer: result}
	}
	if envelope["error"] == nil {
		t.Fatalf("%s answered %d with neither a result nor an error: %s", name, status, raw)
	}
	return reply{IsError: true, Answer: map[string]any{"error": envelope["error"]}}
}

func (c *client) rest(t *testing.T, p person, method, route string, body any) reply {
	t.Helper()
	status, raw := c.send(t, p, method, "/api/v1/"+route, body, nil)
	return reply{IsError: status >= http.StatusBadRequest, Answer: map[string]any{"status": status, "body": decode(t, raw)}}
}

// waitForKeys returns once Relaticle reads the issuer's key, and answers 503 until then: Docker Desktop
// takes a moment to forward a port just opened.
func (c *client) waitForKeys(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		status, raw := c.exchange(t, anna, http.MethodPost, "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}, nil)
		if status != http.StatusServiceUnavailable {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("Relaticle cannot read the issuer's key: %s", raw)
		}
		time.Sleep(time.Second)
	}
}

// send stops the recording at a 401, a 429 or a 5xx: none of them answers the question asked.
func (c *client) send(t *testing.T, p person, method, path string, body any, headers map[string]string) (int, []byte) {
	t.Helper()
	status, raw := c.exchange(t, p, method, path, body, headers)
	if status == http.StatusUnauthorized || status == http.StatusTooManyRequests || status >= http.StatusInternalServerError {
		t.Fatalf("%s %s as %s: %d %s", method, path, p.Name, status, raw)
	}
	return status, raw
}

func (c *client) exchange(t *testing.T, p person, method, path string, body any, headers map[string]string) (int, []byte) {
	t.Helper()
	c.pace(p)
	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		payload = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(t.Context(), method, c.base+path, payload)
	if err != nil {
		t.Fatal(err)
	}
	if c.tokens[p.Subject] == "" {
		c.tokens[p.Subject] = c.issuer.token(t, p)
	}
	request.Header.Set("Authorization", "Bearer "+c.tokens[p.Subject])
	request.Header.Set("X-Aura-Identity-Role", p.Role)
	request.Header.Set("Accept", "application/json")
	if path == "/mcp" {
		request.Header.Set("Accept", "application/json, text/event-stream")
	}
	request.Header.Set("Content-Type", "application/json")
	crmtest.SetHeaders(request, headers)
	response, err := c.http.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = response.Body.Close() }()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return response.StatusCode, raw
}

func (c *client) pace(p person) {
	now := time.Now()
	recent := slices.DeleteFunc(c.calls[p.Subject], func(at time.Time) bool { return now.Sub(at) > time.Minute })
	if len(recent) >= callsPerMinute {
		time.Sleep(time.Until(recent[0].Add(time.Minute + time.Second)))
	}
	c.calls[p.Subject] = append(recent, time.Now())
}

// decode keeps every number as Relaticle wrote it: 10.0 and 10 are two answers.
func decode(t *testing.T, raw []byte) any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("not JSON (%v): %s", err, raw)
	}
	return value
}

// at reads one value inside an answer by the names on the way to it; nil when it is not there.
func at(value any, path string) any {
	for name := range strings.SplitSeq(path, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[name]
	}
	return value
}
