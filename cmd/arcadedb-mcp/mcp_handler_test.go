package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/mcpresource"
)

// memoryHandlerFixture serves the memory as run() does and returns its MCP address. The token
// check has its own tests in internal/mcpresource: here every request carries one it accepts.
func memoryHandlerFixture(t *testing.T) string {
	t.Helper()
	server := newServer(&tenants{resolver: &spyTenantResolver{}}, testClock, "")
	accept := func(context.Context, string, *http.Request) (*auth.TokenInfo, error) {
		return &auth.TokenInfo{Expiration: time.Now().Add(time.Hour), Scopes: []string{defaultOAuthScope}}, nil
	}
	mux := mcpresource.Mux(mcpresource.Config{Scope: defaultOAuthScope}, accept, defaultBodyMaxBytes, server)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Authorization", "Bearer accepted")
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts.URL + "/mcp/"
}

// The client is built the way internal/mcp.SDKClientOptions builds Aura's: empty
// capabilities and a tool-list-changed handler, which is what makes the SDK open
// subscriptions/listen on a 2026-07-28 peer.
func TestMemoryHandlerNegotiatesProtocol20260728(t *testing.T) {
	endpoint := memoryHandlerFixture(t)
	client := mcp.NewClient(&mcp.Implementation{Name: "handler-test", Version: "1"}, &mcp.ClientOptions{
		Capabilities:           &mcp.ClientCapabilities{},
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {},
	})
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: endpoint}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()

	if got := session.InitializeResult().ProtocolVersion; got != "2026-07-28" {
		t.Fatalf("negotiated protocol = %q, want 2026-07-28", got)
	}
	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	if !slices.ContainsFunc(tools.Tools, func(tool *mcp.Tool) bool { return tool.Name == "memory_search" }) {
		t.Fatalf("tools/list over 2026-07-28 has no memory_search: %d tools", len(tools.Tools))
	}
}

// A client still on the initialize handshake keeps working: it names no session the
// server must remember, and its next request is answered on its own.
func TestMemoryHandlerStillAnswersALegacyClient(t *testing.T) {
	endpoint := memoryHandlerFixture(t)

	initialize := postJSONRPC(t, endpoint, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":`+
		`{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"legacy","version":"1"}}}`)
	if got := initialize.result["protocolVersion"]; got != "2025-11-25" {
		t.Fatalf("initialize protocolVersion = %v, want 2025-11-25", got)
	}
	postJSONRPC(t, endpoint, initialize.sessionID, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	list := postJSONRPC(t, endpoint, initialize.sessionID, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools, _ := list.result["tools"].([]any)
	if len(tools) == 0 {
		t.Fatalf("legacy tools/list returned no tools: %v", list.result)
	}
}

type rpcReply struct {
	result    map[string]any
	sessionID string
}

func postJSONRPC(t *testing.T, url, sessionID, body string) rpcReply {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-11-25")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", body, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("POST %s: status %d", body, resp.StatusCode)
	}
	reply := rpcReply{sessionID: resp.Header.Get("Mcp-Session-Id")}
	var payload bytes.Buffer
	if _, err := payload.ReadFrom(resp.Body); err != nil {
		t.Fatalf("read reply: %v", err)
	}
	for line := range strings.Lines(payload.String()) {
		data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
		if !ok {
			continue
		}
		var message struct {
			Result map[string]any `json:"result"`
		}
		if err := json.Unmarshal([]byte(data), &message); err != nil {
			t.Fatalf("decode %q: %v", data, err)
		}
		reply.result = message.Result
	}
	return reply
}
