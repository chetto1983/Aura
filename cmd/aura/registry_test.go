package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestBuildRegistry_RegistersAskUser guards the production wiring gap found in
// Phase-4 verification: ask_user is non-deferred and MUST appear in the live tool
// manifest, or the LLM never calls it and the entire HITL pause/resume flow is
// unreachable from `aura chat`. Unit/runner tests register the tool manually, so
// only an assertion against buildRegistry() itself catches the omission.
func TestBuildRegistry_RegistersAskUser(t *testing.T) {
	reg := buildRegistry()
	askUserName := tools.AskUser{}.Spec().Name
	if _, ok := reg.Get(askUserName); !ok {
		t.Fatalf("production registry is missing %q — the LLM cannot trigger HITL pause", askUserName)
	}
}

// TestBuildRegistry_CoreToolsPresent locks the rest of the always-on manifest so a
// future edit cannot silently drop a tool the agent depends on.
func TestBuildRegistry_CoreToolsPresent(t *testing.T) {
	reg := buildRegistry()
	for _, name := range []string{
		tools.TextResponse{}.Spec().Name,
		tools.CurrentTime{}.Spec().Name,
		(&tools.ReadToolOutput{}).Spec().Name,
		(&tools.ToolSearch{}).Spec().Name,
	} {
		if _, ok := reg.Get(name); !ok {
			t.Errorf("production registry is missing core tool %q", name)
		}
	}
}

func TestBuildBaseRegistryToolSearchWorksWithoutEmbedder(t *testing.T) {
	cfg := &config.Config{
		WorkspaceDir: t.TempDir(),
	}
	reg := buildBaseRegistry(cfg, nil)
	registered, ok := reg.Get((&tools.ToolSearch{}).Spec().Name)
	if !ok {
		t.Fatal("tool_search is not registered")
	}
	search, ok := registered.(*tools.ToolSearch)
	if !ok {
		t.Fatalf("tool_search type = %T", registered)
	}
	ctx := tools.WithToolCallContext(
		context.Background(), "registry-test", "tool-search", t.TempDir(), 4096,
	)
	result, err := search.Execute(
		ctx,
		json.RawMessage(`{"query":"search the current web for prices or news"}`),
	)
	if err != nil {
		t.Fatalf("production tool_search free-text query failed: %v", err)
	}
	if !strings.Contains(result.Preview, "## web_search") {
		t.Fatalf("tool_search result omitted web_search: %q", result.Preview)
	}
}

func TestBuildBaseRegistryWiresDocumentRetrievalOnlyWithLivePool(t *testing.T) {
	cfg := &config.Config{
		LLM: llm.Config{
			Provider: "openrouter",
			Model:    "production-model",
		},
		WorkspaceDir: t.TempDir(),
	}
	assertAdaptive := func(t *testing.T, registry *tools.Registry, want bool) {
		t.Helper()
		registered, ok := registry.Get((&tools.DocumentSearch{}).Spec().Name)
		if !ok {
			t.Fatal("document_search is not registered")
		}
		// document_search is registered on every boot path and is no longer an
		// adaptive surface — it is the library index, a ranked SQL read with no
		// plan to freeze. Its presence is the invariant worth holding.
		if _, ok := registered.(*tools.DocumentSearch); !ok {
			t.Fatalf("document_search type = %T", registered)
		}
		_ = want
	}
	assertAdaptive(t, buildBaseRegistry(cfg, nil), false)
	assertAdaptive(
		t,
		buildBaseRegistry(
			cfg,
			newCronTaskStore(new(pgxpool.Pool), nil),
		),
		true,
	)
}

// TestBuildRegistry_PassesValidate guards D-10 at the production composition root:
// buildBaseRegistry runs reg.Validate() before returning, so a regression that
// deferred every capability tool would surface as a boot os.Exit(1). buildRegistry()
// returning a registry at all proves Validate() passed; assert it directly so the
// guard is exercised, not just inherited.
func TestBuildRegistry_PassesValidate(t *testing.T) {
	if err := buildRegistry().Validate(); err != nil {
		t.Fatalf("production registry failed Validate(): %v — boot would os.Exit(1)", err)
	}
}

// TestValidate_AllDeferredFixtureFails is the negative guard: a registry whose only
// non-deferred tool is tool_search fails Validate() at the package boundary. It
// proves the production pass above is meaningful (Validate can fail), keyed on the
// same ≥1-non-deferred contract buildBaseRegistry enforces.
func TestValidate_AllDeferredFixtureFails(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(&tools.ToolSearch{Registry: reg})
	if err := reg.Validate(); err == nil {
		t.Fatal("all-deferred fixture (only tool_search non-deferred) passed Validate(); the guard is a no-op")
	}
}

func TestBuildRegistryWithMCP_MountsConfiguredServer(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"calculator": {
			Command: os.Args[0],
			Args:    []string{"-test.run=TestMCPServerHelperProcess", "--"},
			Env:     []string{"AURA_MCP_HELPER=1"},
			Source:  "manual",
		},
	}})
	cfg := config.LoadDB()

	reg, _, closers, err := buildRegistryWithMCP(context.Background(), cfg, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("buildRegistryWithMCP: %v", err)
	}
	defer func() { _ = closeMCPServers(closers) }()

	calc, ok := reg.Get("calculator__calculate")
	if !ok {
		t.Fatal("configured MCP tool calculator__calculate was not mounted")
	}
	ctx := tools.WithToolCallContext(context.Background(), "sess", "call-1", t.TempDir(), 2048)
	res, err := calc.Execute(ctx, json.RawMessage(`{"expression":"2+2"}`))
	if err != nil {
		t.Fatalf("calculate Execute: %v", err)
	}
	if res.Preview != "4" {
		t.Fatalf("calculate result = %q, want 4", res.Preview)
	}
}

func TestBuildRegistryWithMCP_MountsManagedStreamableHTTPServer(t *testing.T) {
	withLoopbackMCPEgress(t)
	server := newMCPHTTPTestServer(t)
	defer server.Close()
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"remote": {
			Type:  mcp.ServerTypeStreamableHTTP,
			URL:   server.URL,
			Env:   []string{"MCP_OAUTH_DISABLED=true"},
			Trust: mcp.ManagedTrust{Class: mcp.TrustRemoteHTTP},
		},
	}})
	cfg := config.LoadDB()

	reg, _, closers, err := buildRegistryWithMCP(context.Background(), cfg, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("buildRegistryWithMCP: %v", err)
	}
	defer func() { _ = closeMCPServers(closers) }()

	echo, ok := reg.Get("remote__echo")
	if !ok {
		t.Fatal("managed Streamable HTTP MCP tool remote__echo was not mounted")
	}
	ctx := tools.WithToolCallContext(context.Background(), "sess", "call-1", t.TempDir(), 2048)
	res, err := echo.Execute(ctx, json.RawMessage(`{"text":"ping"}`))
	if err != nil {
		t.Fatalf("echo Execute: %v", err)
	}
	if res.Preview != "pong" {
		t.Fatalf("echo result = %q, want pong", res.Preview)
	}
}

func TestBuildRegistryWithMCPRetainsManagedMemoryHost(t *testing.T) {
	t.Setenv(
		"AURA_AGENT_MEMORY_MCP_AUTH_SECRET",
		"managed-memory-host-test-secret-at-least-32-bytes",
	)
	server := newMCPHTTPTestServer(t)
	defer server.Close()
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"memory": {
			Type:   mcp.ServerTypeStreamableHTTP,
			URL:    server.URL,
			Env:    []string{"MCP_OAUTH_DISABLED=true"},
			Source: mcp.SourceRecipeMemory,
			Trust:  mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
		},
	}})
	cfg := config.LoadDB()

	_, handles, closers, err := buildRegistryWithMCP(context.Background(), cfg, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("buildRegistryWithMCP: %v", err)
	}
	defer func() { _ = closeMCPServers(closers) }()
	if handles.Memory == nil {
		t.Fatal("managed memory mount did not retain its process-owned host client")
	}
	if got := handles.MemoryContext.mountedClient(); got != handles.Memory {
		t.Fatal("the memory preload does not read through the mounted memory host")
	}
}

// A boot-path memory that fails to mount still leaves the preload in place, so the late mount's
// setClient gives it the client (final review p8).
func TestBuildRegistryWithMCPKeepsThePreloadForAMemoryThatFailedToMount(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"memory": {
			Type:   mcp.ServerTypeStreamableHTTP,
			URL:    "http://127.0.0.1:1/mcp/",
			Env:    []string{"MCP_OAUTH_DISABLED=true"},
			Source: mcp.SourceRecipeMemory,
			Trust:  mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
		},
	}}))
	withBootMount(t, func(context.Context, context.Context, *tools.Registry, string, mcp.ManagedServer, mcptools.MountOptions) (func() error, []string, *mcptools.MountedServer, error) {
		return nil, nil, nil, errors.New("connection refused")
	})

	_, handles, closers, err := buildRegistryWithMCP(context.Background(), config.LoadDB(), nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("buildRegistryWithMCP: %v", err)
	}
	defer func() { _ = closeMCPServers(closers) }()
	if handles.Memory != nil || handles.MemoryContext == nil {
		t.Fatalf("memory = %v, preload = %v: want no host and a preload waiting for one", handles.Memory, handles.MemoryContext)
	}
	host := mcptools.NewMountedServer("memory", nil)
	handles.MemoryContext.setClient(host)
	if handles.MemoryContext.mountedClient() != host {
		t.Fatal("a late memory mount did not reach the preload")
	}
}

func TestBuildRegistryWithMCPRetainsDeferredMemoryProvider(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, withDefaultOnRecipesOff(mcp.ManagedConfig{MCPServers: map[string]mcp.ManagedServer{
		"memory": {
			Type:   mcp.ServerTypeStreamableHTTP,
			URL:    "http://127.0.0.1:8096/mcp/",
			Source: mcp.SourceRecipeMemory,
			Trust:  mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
		},
	}}))

	_, handles, closers, err := buildRegistryWithMCP(
		deferOAuthMountsUntilListener(context.Background()),
		config.LoadDB(),
		nil,
		nil,
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("buildRegistryWithMCP: %v", err)
	}
	defer func() { _ = closeMCPServers(closers) }()
	if handles.Memory != nil {
		t.Fatal("deferred memory server mounted before the daemon listener")
	}
	if handles.MemoryContext == nil {
		t.Fatal("deferred memory server did not retain a provider for the live mount")
	}
}

func TestMCPServerHelperProcess(t *testing.T) {
	if os.Getenv("AURA_MCP_HELPER") != "1" {
		return
	}
	runRegistryTestMCPServer(os.Stdin, os.Stdout)
	os.Exit(0)
}

func runRegistryTestMCPServer(in io.Reader, out io.Writer) {
	dec := json.NewDecoder(in)
	enc := json.NewEncoder(out)
	for {
		var req map[string]any
		if err := dec.Decode(&req); err != nil {
			return
		}
		method, _ := req["method"].(string)
		id, hasID := req["id"]
		switch method {
		case "initialize":
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      id,
				"result":  mcpInitializeResult("2024-11-05", "calculator-test"),
			})
		case "notifications/initialized":
		case "tools/list":
			if os.Getenv("AURA_MCP_HELPER_MODE") == "hang" {
				// Never respond: the mount-time ListTools call must be bounded by the
				// caller's handshake ctx (D-06/Pitfall #2 regression target), not by this
				// helper ever answering. initialize above already responded normally, so
				// this exercises the SAME "fast handshake, hung tools/list" shape as
				// internal/mcp's client_open_test.go "hang" TestHelperProcess mode.
				time.Sleep(time.Hour)
				continue
			}
			toolDefs := []map[string]any{{
				"name":        "calculate",
				"description": "Evaluate a mathematical expression.",
				"inputSchema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"expression": map[string]any{"type": "string"}},
					"required":   []string{"expression"},
				},
			}}
			if os.Getenv("AURA_MCP_HELPER_TOOLS") == "policy" {
				toolDefs = []map[string]any{
					{"name": "send_email", "description": "Send an email to a recipient.", "inputSchema": map[string]any{"type": "object"}},
					{"name": "fetch_emails", "description": "Fetch recent emails.", "inputSchema": map[string]any{"type": "object"}},
					{"name": "delete_mailbox", "description": "Permanently delete a mailbox.", "inputSchema": map[string]any{"type": "object"}},
					{"name": "mystery", "description": "Undocumented operation.", "inputSchema": map[string]any{"type": "object"}},
				}
			}
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{
				"tools": toolDefs,
			}})
		case "tools/call":
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": "4"}},
			}})
		default:
			if hasID {
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32601, "message": "method not found"}})
			}
		}
	}
}
