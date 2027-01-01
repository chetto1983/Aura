package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/mcp"
)

// A remote server is stored when it works or waits for something a person gives it after the save.
func TestARemoteServerIsCheckedBeforeItIsStored(t *testing.T) {
	withLoopbackMCPEgress(t)
	keyed := func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer good" }
	broken := newRemoteMCP(t, anyone)
	broken.setDown(true)
	for name, tc := range map[string]struct {
		url    string
		env    []string
		stored bool
	}{
		"answers":               {url: newRemoteMCP(t, anyone).URL + "/mcp", stored: true},
		"asks for a sign-in":    {url: newRemoteMCP(t, nobody).URL + "/mcp", stored: true},
		"takes the key":         {url: newRemoteMCP(t, keyed).URL + "/mcp", env: []string{"MCP_BEARER_TOKEN=good"}, stored: true},
		"refuses the key":       {url: newRemoteMCP(t, keyed).URL + "/mcp", env: []string{"MCP_BEARER_TOKEN=bad"}},
		"waits for its key":     {url: broken.URL + "/mcp", env: []string{"MCP_HEADER_X-Api-Key="}, stored: true},
		"fails":                 {url: broken.URL + "/mcp"},
		"nobody at the address": {url: "http://127.0.0.1:1/mcp"},
	} {
		t.Run(name, func(t *testing.T) {
			withMemoryMCPRegistry(t)
			_, err := (mcpWriteAdapter{}).InstallServer(t.Context(), "admin", agui.MCPInstallRequest{Name: "remote", URL: tc.url, Env: tc.env})
			_, stored := readMCPRegistry(t).MCPServers["remote"]
			if stored != tc.stored || (err == nil) != tc.stored {
				t.Fatalf("stored %v, err %v; want stored %v", stored, err, tc.stored)
			}
			if err != nil && (!strings.Contains(err.Error(), "was not installed") || strings.Contains(err.Error(), "bad")) {
				t.Errorf("err = %v, want it to say nothing was installed, without the key", err)
			}
		})
	}
}

// A server that is off must not hold back the ones behind it.
func TestAServerThatHangsDoesNotHoldBackTheOthers(t *testing.T) {
	hang := make(chan struct{})
	hanging := newRemoteMCP(t, func(*http.Request) bool { <-hang; return false })
	t.Cleanup(func() { close(hang) })
	servers := map[string]mcp.ManagedServer{"a-hangs": hanging.managed(), "b-answers": newRemoteMCP(t, anyone).managed()}
	live, _ := restartedMount(t, newFakeGrantStore(), servers)

	go live.mountDeferred(t.Context(), servers)
	start := time.Now()
	eventually(t, func() bool { return live.Mounted("b-answers") }, "the server behind the one that hangs never mounted")
	if waited := time.Since(start); waited > 3*time.Second {
		t.Errorf("mounted after %s", waited)
	}
}
