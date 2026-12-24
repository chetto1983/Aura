package mcptools

import (
	"context"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

// titledClient connects a real client to an in-process server declaring title.
func titledClient(t *testing.T, ctx context.Context, title string, o mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
	t.Helper()
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fixture", Title: title, Version: "0.0.1"}, nil)
	server.AddTool(mustTool("ping", "ping", nil, nil), trivialToolHandler)
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	return connectClient(ctx, clientTransport, o)
}

func TestDeclaredTitleOfAnAttachedSession(t *testing.T) {
	for declared, want := range map[string]string{"Fogli": "Fogli", "  ": "", "": ""} {
		srv := NewMountedServer("fixture", nil)
		session, err := titledClient(t, t.Context(), declared, mcp.SessionOptions{})
		if err != nil {
			t.Fatal(err)
		}
		attachForTest(t, srv, session)
		if got := srv.DeclaredTitle(); got != want {
			t.Errorf("declared %q: DeclaredTitle = %q, want %q", declared, got, want)
		}
	}
	var none *MountedServer
	if none.DeclaredTitle() != "" {
		t.Error("a server never mounted has a title")
	}
}

// A box or OAuth server's sessions are the identities' own: the mount's target still learns the
// title, and keeps it after it is closed.
func TestDeclaredTitleOfAnIdentityScopedMount(t *testing.T) {
	ctx := identityctx.WithIdentityID(t.Context(), "ada")
	connect := func(_, hctx context.Context, o mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
		return titledClient(t, hctx, "Sheets", o)
	}
	closer, _, host, err := openIdentityScopedMount(context.Background(), ctx, tools.NewRegistry(), "fixture",
		defaultBridgePolicy("fixture"), MountOptions{}, connect, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := closer(); err != nil {
		t.Fatal(err)
	}
	if got := host.DeclaredTitle(); got != "Sheets" {
		t.Errorf("DeclaredTitle = %q, want Sheets", got)
	}
}
