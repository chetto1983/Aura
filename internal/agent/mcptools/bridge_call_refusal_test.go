package mcptools

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/mcp"
)

// refusingSDKFixture is a real SDK endpoint whose every tools/call is answered with status and
// body, as Google's Maps MCP answers a call without its key (measured 2026-12-13).
func refusingSDKFixture(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fixture-refusing", Version: "0.0.1"}, nil)
	srv.AddTool(mustTool("search_places", "Search places.", nil, nil), trivialToolHandler)
	handler := sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return srv }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if bytes.Contains(raw, []byte(`"tools/call"`)) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		for session := range srv.Sessions() {
			_ = session.Close()
		}
		ts.Close()
	})
	return ts
}

func executeRefused(t *testing.T, status int, body string) error {
	t.Helper()
	reg := tools.NewRegistry()
	if _, err := mountFixtureURL(t, reg, "maps", refusingSDKFixture(t, status, body).URL); err != nil {
		t.Fatalf("mount: %v", err)
	}
	bridged, ok := reg.Get("maps__search_places")
	if !ok {
		t.Fatal("maps__search_places was not mounted")
	}
	_, err := bridged.Execute(context.Background(), json.RawMessage(`{"textQuery":"pizzerie a Caraglio"}`))
	return err
}

// The model read `sending "tools/call": Forbidden` and invented a configuration field; it must
// read the server's sentence and where the credential is set.
func TestABridgedCallCarriesTheServersRefusal(t *testing.T) {
	err := executeRefused(t, http.StatusForbidden,
		`{"id":2,"jsonrpc":"2.0","result":{"content":[{"text":"Permission denied on the service.","type":"text"}],"isError":true}}`)
	if err == nil {
		t.Fatal("a refused call returned no error")
	}
	for _, want := range []string{"HTTP 403", "Permission denied on the service.", `"maps"`, "an HTTP header or a Bearer token", "Modifica ambiente"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestABridgedServerErrorIsNotACredentialRefusal(t *testing.T) {
	err := executeRefused(t, http.StatusInternalServerError, "boom")
	if err == nil {
		t.Fatal("a 500 returned no error")
	}
	if strings.Contains(err.Error(), "Bearer token") {
		t.Fatalf("a 500 was explained as a credential refusal: %q", err)
	}
}

// A refused call can find its session dead and redial before it returns. The redial's own requests
// (the new session's handshake, the re-read of its tools) answer 200 and are no answer to the call, so
// the refusal it met must survive them. In CI the redial raced the call 1 run in 10 and the model got
// a bare "Forbidden" again (measured 2026-12-15).
func TestARedialKeepsTheCallsRefusal(t *testing.T) {
	reg := tools.NewRegistry()
	ts := refusingSDKFixture(t, http.StatusForbidden,
		`{"id":2,"jsonrpc":"2.0","result":{"content":[{"text":"Permission denied on the service.","type":"text"}],"isError":true}}`)
	if _, err := mountFixtureURL(t, reg, "maps", ts.URL); err != nil {
		t.Fatalf("mount: %v", err)
	}
	bridged, ok := reg.Get("maps__search_places")
	if !ok {
		t.Fatal("maps__search_places was not mounted")
	}
	srv := bridged.(*bridgedTool).srv
	session, err := srv.currentSession()
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	ctx, refused := mcp.WatchRefusals(context.Background())
	if _, err := callOnSession(ctx, session, "search_places", map[string]any{"textQuery": "pizza"}); err == nil {
		t.Fatal("a refused call returned no error")
	}
	if _, ok := refused(); !ok {
		t.Fatal("the 403 was not recorded")
	}
	if _, err := srv.redialAfterTransport(ctx, session); err != nil {
		t.Fatalf("redial: %v", err)
	}
	if r, ok := refused(); !ok || r.Status != http.StatusForbidden || r.Text != "Permission denied on the service." {
		t.Fatalf("after the redial the call's refusal is %+v (recorded %v), want the 403 and its text", r, ok)
	}
}
