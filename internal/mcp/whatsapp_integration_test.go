//go:build whatsapp_integration

// Live Aura-owned WhatsApp remote-MCP tier. It drives one authenticated
// Streamable HTTP sessions for two OAuth subjects, proving both tenant isolation
// and fail-closed handling when the bearer is absent.
package mcp

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/testenv"
	_ "github.com/mattn/go-sqlite3"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	whatsAppTenantA     = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	whatsAppTenantB     = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	whatsAppTenantOnlyA = "tenant-a-only"
	whatsAppTenantOnlyB = "tenant-b-only"
)

func whatsAppEndpointOrGate(t *testing.T) string {
	t.Helper()
	if endpoint := strings.TrimSpace(os.Getenv("AURA_WHATSAPP_MCP_URL")); endpoint != "" {
		return endpoint
	}
	if port := strings.TrimSpace(os.Getenv("AURA_WHATSAPP_MCP_PORT")); port != "" {
		return "http://127.0.0.1:" + port + "/mcp"
	}
	testenv.Unavailable(t, "set AURA_WHATSAPP_MCP_URL (or AURA_WHATSAPP_MCP_PORT) and start the WhatsApp remote MCP")
	return ""
}

func TestWhatsAppServerLiveTenantIsolation(t *testing.T) {
	endpoint := whatsAppEndpointOrGate(t)
	storeRoot := testenv.Require(t, "AURA_WHATSAPP_STORE_ROOT")
	issuer := newOAuthResourceIssuer(t)
	tokenA := issuer.token(t, endpoint, whatsAppTenantA)
	tokenB := issuer.token(t, endpoint, whatsAppTenantB)
	reapIdleHTTPConns(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	assertOAuthResourceAuthenticates(t, ctx, issuer, endpoint, tokenA)
	sessionA := openOAuthResourceSession(t, ctx, issuer, "whatsapp-a", endpoint, tokenA)
	sessionB := openOAuthResourceSession(t, ctx, issuer, "whatsapp-b", endpoint, tokenB)
	assertOAuthResourceRejectsAnonymous(t, ctx, "whatsapp-anonymous", endpoint)

	if result := sessionA.InitializeResult(); result == nil || strings.TrimSpace(result.ProtocolVersion) == "" {
		t.Error("WhatsApp MCP InitializeResult().ProtocolVersion is empty")
	}
	advertised := drainSDKToolsForTest(t, ctx, sessionA)
	assertWhatsAppDeclarations(t, advertised)

	startWhatsAppRuntime(t, ctx, whatsAppTenantA)
	startWhatsAppRuntime(t, ctx, whatsAppTenantB)
	seedWhatsAppChat(t, ctx, storeRoot, whatsAppTenantA, whatsAppTenantOnlyA)
	seedWhatsAppChat(t, ctx, storeRoot, whatsAppTenantB, whatsAppTenantOnlyB)
	tenantA := callWhatsApp(t, ctx, sessionA)
	tenantB := callWhatsApp(t, ctx, sessionB)
	if !strings.Contains(tenantA, whatsAppTenantOnlyA) || strings.Contains(tenantA, whatsAppTenantOnlyB) {
		t.Fatalf("tenant A WhatsApp surface is not isolated: %s", tenantA)
	}
	if !strings.Contains(tenantB, whatsAppTenantOnlyB) || strings.Contains(tenantB, whatsAppTenantOnlyA) {
		t.Fatalf("tenant B WhatsApp surface is not isolated: %s", tenantB)
	}
}

func startWhatsAppRuntime(t *testing.T, ctx context.Context, identity string) {
	t.Helper()
	gatewayURL := strings.TrimSpace(testenv.Require(t, "AURA_WHATSAPP_GATEWAY_URL"))
	bridgeToken := strings.TrimSpace(testenv.Require(t, "AURA_WHATSAPP_BRIDGE_TOKEN"))
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, gatewayURL, nil)
	if err != nil {
		t.Fatalf("create WhatsApp gateway request for %s: %v", identity, err)
	}
	request.Header.Set("Authorization", "Bearer "+bridgeToken)
	request.Header.Set("X-Tenant-ID", identity)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("start WhatsApp runtime for %s: %v", identity, err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("start WhatsApp runtime for %s: HTTP %d", identity, response.StatusCode)
	}
}

func seedWhatsAppChat(t *testing.T, ctx context.Context, root, identity, marker string) {
	t.Helper()
	path := filepath.Join(root, "tenants", identity, "store", "messages.db")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("tenant runtime database was not created: %s", path)
		}
		time.Sleep(50 * time.Millisecond)
	}
	db, err := sql.Open("sqlite3", "file:"+path+"?_busy_timeout=5000")
	if err != nil {
		t.Fatalf("open tenant database %s: %v", identity, err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx,
		"INSERT OR REPLACE INTO chats (jid, name, last_message_time) VALUES (?, ?, ?)",
		marker+"@s.whatsapp.net", marker, nil); err != nil {
		t.Fatalf("seed tenant database %s: %v", identity, err)
	}
}

func callWhatsApp(t *testing.T, ctx context.Context, session *sdkmcp.ClientSession) string {
	t.Helper()
	result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "list_chats",
		Arguments: map[string]any{"include_last_message": false},
	})
	if err != nil {
		t.Fatalf("CallTool list_chats: %v", err)
	}
	payload, isError := DecodeToolPayload(result)
	text := payload.Text
	if isError {
		t.Fatalf("CallTool list_chats returned isError: %s", text)
	}
	return text
}

// assertWhatsAppDeclarations compares the running image's tools/list with the file captured from it.
// Aura reads a send's tier, recipients and text from there alone, so an image that moves one of them
// must move the file and the test that reads it (internal/agent/mcptools).
func assertWhatsAppDeclarations(t *testing.T, advertised []*sdkmcp.Tool) {
	t.Helper()
	raw, err := os.ReadFile("../agent/mcptools/testdata/whatsapp_tools_list.json")
	if err != nil {
		t.Fatal(err)
	}
	var captured []*sdkmcp.Tool
	if err := json.Unmarshal(raw, &captured); err != nil {
		t.Fatal(err)
	}
	byName := func(tools []*sdkmcp.Tool) map[string]string {
		out := make(map[string]string, len(tools))
		for _, tool := range tools {
			encoded, err := json.Marshal(tool)
			if err != nil {
				t.Fatal(err)
			}
			out[tool.Name] = string(encoded)
		}
		return out
	}
	want, got := byName(captured), byName(advertised)
	for name := range want {
		if got[name] != want[name] {
			t.Errorf("%s: the image serves\n%s\nwant\n%s", name, got[name], want[name])
		}
	}
	if len(got) != len(want) {
		t.Errorf("the image serves %d tools, want %d", len(got), len(want))
	}
}
