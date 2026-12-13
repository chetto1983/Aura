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
