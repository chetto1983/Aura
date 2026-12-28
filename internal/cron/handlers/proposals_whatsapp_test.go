package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/mcp"
)

// mountedWhatsApp is the registry a run finds with the deployed WhatsApp server mounted as its
// recipe is: the tools it declared when its image was recorded.
func mountedWhatsApp(t *testing.T) *tools.Registry {
	t.Helper()
	raw, err := os.ReadFile("../../agent/mcptools/testdata/whatsapp_tools_list.json")
	if err != nil {
		t.Fatal(err)
	}
	var listed []*sdkmcp.Tool
	if err := json.Unmarshal(raw, &listed); err != nil {
		t.Fatal(err)
	}
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "whatsapp", Version: "0"}, nil)
	for _, tool := range listed {
		server.AddTool(tool, func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			return &sdkmcp.CallToolResult{}, nil
		})
	}
	served := httptest.NewServer(sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return server }, nil))
	t.Cleanup(func() {
		for session := range server.Sessions() {
			_ = session.Close()
		}
		served.Close()
	})
	recipe := mcp.ManagedServer{
		Type: mcp.ServerTypeStreamableHTTP, URL: served.URL, Source: "recipe:whatsapp",
		Env: []string{"MCP_OAUTH_DISABLED=true"}, Trust: mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe},
	}
	registry := tools.NewRegistry()
	closer, _, _, err := mcptools.MountManagedServerWithOptions(context.Background(), context.Background(), registry,
		"whatsapp", recipe, mcptools.MountOptions{Egress: mcp.RuntimeEgressPolicy(false, recipe)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closer() })
	return registry
}

func TestTheLookHasWhatsAppsReadingToolsAndNoneThatSends(t *testing.T) {
	parent := mountedWhatsApp(t)
	var names []string
	for _, tool := range readingRegistry(parent).All() {
		names = append(names, strings.TrimPrefix(tool.Spec().Name, "whatsapp__"))
	}
	slices.Sort(names)
	want := []string{"get_chat", "get_contact", "get_contact_chats", "get_direct_chat_by_contact", "get_last_interaction",
		"get_media_data", "get_message_context", "list_chats", "list_messages", "search_contacts"}
	if !slices.Equal(names, want) {
		t.Errorf("the look has %q, want %q", names, want)
	}
	if left := len(parent.All()) - len(names); left != 5 {
		t.Errorf("%d tools are kept from the look, want the four sends and download_media", left)
	}
}

func TestTheLookIsAskedToReadWhatsApp(t *testing.T) {
	t.Parallel()
	h, client := lookHandler(t, seenPage(), agenttest.TextChunks("stop", "[]"))
	if _, err := look(t, h); err != nil {
		t.Fatal(err)
	}
	goal := lastUserMessage(t, client)
	want := "If WhatsApp tools are there, load them too and read the chats of the last three days with one person, " +
		"never a group, for what asks me something and has no answer from me yet; if they fail, go on without them."
	if !strings.Contains(goal, want) {
		t.Errorf("the goal lacks %q:\n%s", want, goal)
	}
}

func TestWhatsAppDownDuringALookDoesNotSpoilIt(t *testing.T) {
	t.Parallel()
	page := seenPage()
	h, _ := lookHandler(t, page,
		agenttest.ToolCallTurn(agenttest.MakeToolCall("c1", "whatsapp__list_chats", `{}`)),
		agenttest.TextChunks("stop", lookAnswer))
	h.Job.Deps.Registry.Register(lookTool{spec: tools.Spec{Name: "whatsapp__list_chats", MCPServer: "whatsapp"},
		calls: new(int), err: errors.New("connection refused")})
	if summary, err := look(t, h); err != nil || summary != "proposals=1" || len(page.replaced) != 1 {
		t.Fatalf("summary = %q, %v, replaced %v", summary, err, page.replaced)
	}
}
