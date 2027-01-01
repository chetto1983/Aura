package main

import (
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
)

// What people answered for a name is deleted only when another server comes to stand behind it.
func TestChangedHands(t *testing.T) {
	t.Setenv("AURA_IN_CONTAINER", "1")
	custom := func(url string) mcp.ManagedServer {
		return mcp.ManagedServer{Type: mcp.ServerTypeStreamableHTTP, URL: url, Source: "custom"}
	}
	rows := func(servers map[string]mcp.ManagedServer) mcp.ManagedConfig {
		return mcp.ManagedConfig{MCPServers: servers}
	}
	none := rows(nil)
	whatsapp := disabled(mcp.ManagedServer{Type: mcp.ServerTypeStreamableHTTP, URL: "http://whatsapp:8080/mcp/", Source: "recipe:whatsapp"})
	wiki := rows(map[string]mcp.ManagedServer{"wiki": custom("https://a.example/mcp")})
	offWiki := rows(map[string]mcp.ManagedServer{"wiki": disabled(custom("https://a.example/mcp"))})

	for name, tc := range map[string]struct {
		current, next mcp.ManagedConfig
		want          []string
	}{
		"added":                       {none, wiki, []string{"wiki"}},
		"removed":                     {wiki, none, []string{"wiki"}},
		"removed while off":           {offWiki, none, []string{"wiki"}},
		"switched off":                {wiki, offWiki, nil},
		"a default recipe's override": {none, rows(map[string]mcp.ManagedServer{"whatsapp": whatsapp}), nil},
		"the override taken back":     {rows(map[string]mcp.ManagedServer{"whatsapp": whatsapp}), none, nil},
		"a custom one gives way to the default recipe": {
			rows(map[string]mcp.ManagedServer{"whatsapp": custom("https://a.example/mcp")}), none, []string{"whatsapp"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := changedHands(tc.current, tc.next)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("changedHands = (%v, %v), want %v", got, err, tc.want)
			}
		})
	}
}
