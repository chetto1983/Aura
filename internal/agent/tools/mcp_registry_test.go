package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// mapsRegistryAnswer has the shape the official registry returned for "mapstools" on 2026-12-13.
const mapsRegistryAnswer = `{"servers":[{"server":{"name":"com.googleapis.mapstools/mcp","description":"Google Maps tools",` +
	`"version":"1.0.0","websiteUrl":"https://developers.google.com/maps",` +
	`"remotes":[{"type":"streamable-http","url":"https://mapstools.googleapis.com/mcp"}]},"_meta":{}}],` +
	`"metadata":{"count":1}}`

const braveRegistryAnswer = `{"servers":[{"server":{"name":"io.example/brave","description":"Brave search","version":"2.0.0",` +
	`"packages":[{"registryType":"npm","identifier":"@example/brave-mcp","version":"2.0.0","runtimeHint":"npx",` +
	`"environmentVariables":[{"name":"BRAVE_API_KEY","isRequired":true,"isSecret":true}]},` +
	`{"registryType":"oci","identifier":"docker.io/example/brave","version":"2.0.0"}]}}]}`

func registryServer(t *testing.T, status int, body string, seen *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			*seen = r.URL.Path + "?" + r.URL.RawQuery
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRegistryClientSearch(t *testing.T) {
	var seen string
	srv := registryServer(t, http.StatusOK, mapsRegistryAnswer, &seen)
	got, err := NewRegistryClient(srv.URL, srv.Client()).Search(context.Background(), "maps", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if seen != "/v0/servers?limit=10&search=maps" {
		t.Fatalf("request = %q", seen)
	}
	if len(got) != 1 || got[0].Name != "com.googleapis.mapstools/mcp" || len(got[0].Remotes) != 1 ||
		got[0].Remotes[0].URL != "https://mapstools.googleapis.com/mcp" {
		t.Fatalf("servers = %#v", got)
	}
}

func searchWith(t *testing.T, srv *httptest.Server, args string) (ToolResult, error) {
	t.Helper()
	tool := &MCPServerTool{Backend: newFakeMCPServerBackend(), Registry: NewRegistryClient(srv.URL, srv.Client())}
	return runMCPServer(t, tool, context.Background(), mcpOperator, args)
}

func TestMCPServerSearchRendersInstallable(t *testing.T) {
	res, err := searchWith(t, registryServer(t, http.StatusOK, braveRegistryAnswer, nil), `{"action":"search","query":"brave"}`)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for _, s := range []string{"io.example/brave", "npx", "@example/brave-mcp", "BRAVE_API_KEY (required, secret)", "not installable here"} {
		if !strings.Contains(res.Preview, s) {
			t.Errorf("search lacks %q:\n%s", s, res.Preview)
		}
	}
	if res.Provenance == nil || res.Provenance.Trust != TrustUntrusted {
		t.Fatalf("provenance = %#v, want untrusted", res.Provenance)
	}
}

func TestMCPServerSearchLimitCapped(t *testing.T) {
	for _, tc := range []struct{ args, want string }{
		{`{"action":"search","query":"x","limit":100}`, "limit=30"},
		{`{"action":"search","query":"x"}`, "limit=10"},
	} {
		var seen string
		if _, err := searchWith(t, registryServer(t, http.StatusOK, `{"servers":[]}`, &seen), tc.args); err != nil {
			t.Fatalf("%s: %v", tc.args, err)
		}
		if !strings.Contains(seen, tc.want) {
			t.Errorf("%s: request %q, want %s", tc.args, seen, tc.want)
		}
	}
}

func TestMCPServerSearchRegistryFailure(t *testing.T) {
	for name, srv := range map[string]*httptest.Server{
		"500":       registryServer(t, http.StatusInternalServerError, "boom", nil),
		"malformed": registryServer(t, http.StatusOK, `{"servers":[`, nil),
		"too large": registryServer(t, http.StatusOK, `{"servers":[],"pad":"`+strings.Repeat("x", registryMaxBytes)+`"}`, nil),
	} {
		if _, err := searchWith(t, srv, `{"action":"search","query":"x"}`); err == nil || !strings.Contains(err.Error(), "MCP registry") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestRegistryClientFollowsNoRedirect(t *testing.T) {
	elsewhere := registryServer(t, http.StatusOK, mapsRegistryAnswer, nil)
	srv := httptest.NewServer(http.RedirectHandler(elsewhere.URL+"/v0/servers", http.StatusFound))
	t.Cleanup(srv.Close)
	if got, err := NewRegistryClient(srv.URL, srv.Client()).Search(context.Background(), "maps", 10); err == nil || !strings.Contains(err.Error(), "HTTP 302") {
		t.Fatalf("Search = %v, %v; want the redirect refused", got, err)
	}
}

func TestMCPServerSearchUnobservedAndEmpty(t *testing.T) {
	srv := registryServer(t, http.StatusOK, `{"servers":[]}`, nil)
	tool := &MCPServerTool{Backend: newFakeMCPServerBackend(), Registry: NewRegistryClient(srv.URL, srv.Client())}
	res, err := runMCPServer(t, tool, WithUnobservedDispatch(context.Background()), mcpOperator, `{"action":"search","query":"nothing"}`)
	if err != nil || !strings.Contains(res.Preview, "No MCP server") {
		t.Fatalf("search = %q, %v", res.Preview, err)
	}
	if _, err := runMCPServer(t, tool, context.Background(), mcpOperator, `{"action":"search"}`); err == nil {
		t.Fatal("a search without a query must be refused")
	}
}
