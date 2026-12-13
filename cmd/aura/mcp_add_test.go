package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
)

func TestParseMCPAddArgsReadsBothShapes(t *testing.T) {
	name, stdio, err := parseMCPAddArgs([]string{"fetch", "--env", "MODE=x", "--box", "--init-timeout", "60", "--", "uvx", "mcp-server-fetch==2026.8.18"})
	if err != nil || name != "fetch" {
		t.Fatalf("stdio: %q, %v", name, err)
	}
	if stdio.Command != "uvx" || !slices.Equal(stdio.Args, []string{"mcp-server-fetch==2026.8.18"}) ||
		!slices.Equal(stdio.Env, []string{"MODE=x"}) || !mcp.IsBoxRuntime(stdio) || stdio.Runtime.InitTimeoutSec != 60 ||
		stdio.Trust.Class != mcp.TrustBlocked || !*stdio.Enabled {
		t.Fatalf("stdio = %#v", stdio)
	}

	_, remote, err := parseMCPAddArgs([]string{"gh", "--disabled", "--url", " https://mcp.example.test/mcp "})
	if err != nil {
		t.Fatalf("remote: %v", err)
	}
	if remote.URL != "https://mcp.example.test/mcp" || remote.Type != mcp.ServerTypeStreamableHTTP ||
		remote.Command != "" || *remote.Enabled || remote.Trust.Class != mcp.TrustBlocked {
		t.Fatalf("remote = %#v", remote)
	}
	if kind, _, err := mcp.Classify(remote); err != nil || kind != mcp.ServerTypeStreamableHTTP {
		t.Fatalf("classify remote = %q, %v", kind, err)
	}
}

// A remote server's credential is named the way its vendor documents it, the header itself.
func TestParseMCPAddArgsTakesHeaders(t *testing.T) {
	_, server, err := parseMCPAddArgs([]string{"maps", "--url", "https://a.test/mcp",
		"--header", "X-Goog-Api-Key: k", "--header", " X-Aura-Misura :1 "})
	if err != nil {
		t.Fatalf("parseMCPAddArgs: %v", err)
	}
	if want := []string{"MCP_HEADER_X-Goog-Api-Key=k", "MCP_HEADER_X-Aura-Misura=1"}; !slices.Equal(server.Env, want) {
		t.Fatalf("Env = %q, want %q", server.Env, want)
	}
}

func TestParseMCPAddArgsRefusals(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "usage:"},
		{[]string{" "}, "name cannot be empty"},
		{[]string{"x"}, "usage:"},
		{[]string{"x", "--"}, "usage:"},
		{[]string{"x", "--env"}, "requires KEY=VALUE"},
		{[]string{"x", "--env", "VALUE"}, "must be KEY=VALUE"},
		{[]string{"x", "--trust", "remote"}, "must be local"},
		{[]string{"x", "--url"}, "--url requires a URL"},
		{[]string{"x", "--bogus"}, "unknown mcp add option"},
		{[]string{"x", "--url", "https://a.test", "--", "node", "s.js"}, "two different servers"},
		{[]string{"x", "--url", "https://a.test", "--box"}, "apply to a stdio server"},
		{[]string{"x", "--url", "https://a.test", "--trust", "local"}, "apply to a stdio server"},
		{[]string{"x", "--url", "https://a.test", "--init-timeout", "60"}, "apply to a stdio server"},
		{[]string{"x", "--url", "https://a.test", "--env", "GOOGLE_MAPS_API_KEY=k"}, "GOOGLE_MAPS_API_KEY is never sent"},
		{[]string{"x", "--url", "https://a.test", "--header"}, `--header requires "Name: value"`},
		{[]string{"x", "--url", "https://a.test", "--header", "X-Goog-Api-Key"}, "--header"},
		{[]string{"x", "--url", "https://a.test", "--header", ": k"}, "--header"},
		{[]string{"x", "--url", "https://a.test", "--header", "X Goog: k"}, "--header"},
		{[]string{"x", "--url", "https://a.test", "--header", "X_Goog: k"}, "--header"},
		{[]string{"x", "--header", "X-K: v", "--", "srv"}, "--header"},
		{[]string{"x", "--url", "https://a.test", "--header", "X-K:"}, "--header"},
		{[]string{"x", "--url", "https://a.test", "--header", "X-K: a\r\nX-Evil: b"}, "--header"},
		{[]string{"x", "--url", "https://a.test", "--header", "X-K: a", "--header", "x-k: b"}, "--header"},
	} {
		if _, _, err := parseMCPAddArgs(tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: err = %v, want %q", tc.args, err, tc.want)
		}
	}
}

// Every HTTP recipe is a remote server, so an --env it would never send is refused before the
// registry is written.
func TestMCPInstallRefusesAKeyARemoteRecipeIgnores(t *testing.T) {
	withMemoryMCPRegistry(t)
	seedMCPRegistry(t, mcp.ManagedConfig{})
	err := runMCPCommand(context.Background(), nil, []string{"install", "whatsapp", "--env", "WHATSAPP_TOKEN=k"}, io.Discard)
	if ignored, ok := errors.AsType[*mcp.RemoteEnvIgnoredError](err); !ok || ignored.Key != "WHATSAPP_TOKEN" {
		t.Fatalf("mcp install = %v, want *mcp.RemoteEnvIgnoredError for WHATSAPP_TOKEN", err)
	}
	if _, ok := readMCPRegistry(t).MCPServers["whatsapp"]; ok {
		t.Fatal("a refused install left a registry row")
	}
}

// The remote install the cockpit previews as `aura mcp add <name> --url <url>` runs and stores
// the server the cockpit would.
func TestMCPAddURLStoresARemoteServer(t *testing.T) {
	withMemoryMCPRegistry(t)
	var out bytes.Buffer
	if err := runMCPCommand(context.Background(), nil, []string{"add", "gh", "--url", "https://mcp.example.test/mcp"}, &out); err != nil {
		t.Fatalf("mcp add --url: %v", err)
	}
	server, ok := readMCPRegistry(t).MCPServers["gh"]
	if !ok || server.URL != "https://mcp.example.test/mcp" || server.Type != mcp.ServerTypeStreamableHTTP {
		t.Fatalf("stored %#v", server)
	}
	if kind, trust, _ := mcp.Classify(server); kind != mcp.ServerTypeStreamableHTTP || trust != mcp.TrustBlocked {
		t.Fatalf("an added URL is %q/%q, want blocked until approved", kind, trust)
	}
	if err := runMCPCommand(context.Background(), nil, []string{"trust", "gh", "--class", mcp.TrustRemoteHTTP, "--reason", "reviewed"}, &out); err != nil {
		t.Fatalf("mcp trust --class remote_http: %v", err)
	}
	if _, trust, err := mcp.Classify(readMCPRegistry(t).MCPServers["gh"]); err != nil || trust != mcp.TrustRemoteHTTP {
		t.Fatalf("after trust: %q, %v", trust, err)
	}
}
