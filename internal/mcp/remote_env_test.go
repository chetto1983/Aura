package mcp

import (
	"errors"
	"strings"
	"testing"
)

// The lab VM's Maps MCP, 2026-12-13: the key was saved as GOOGLE_MAPS_API_KEY, a name a remote
// server never sends, and every call was refused for an afternoon with nothing said.
func TestRefuseIgnoredRemoteEnv(t *testing.T) {
	t.Parallel()
	remote := func(env ...string) ManagedServer {
		return ManagedServer{Type: ServerTypeStreamableHTTP, URL: "https://mapstools.googleapis.com/mcp", Env: env}
	}
	accepted := []string{
		"MCP_HEADER_X_GOOG_API_KEY=x",
		"MCP_BEARER_TOKEN=x",
		envOAuthClientID + "=x",
		envOAuthClientSecret + "=x",
		envOAuthScopes + "=x",
		envOAuthAuthURL + "=https://auth.example/authorize",
		envOAuthTokenURL + "=https://auth.example/token",
		envOAuthRedirectURL + "=https://aura.example/cb",
		envOAuthDisabled + "=true",
		" " + envOAuthScopes + " =x",
	}
	for _, entry := range accepted {
		if err := RefuseIgnoredRemoteEnv("maps", remote(entry)); err != nil {
			t.Errorf("%s: %v, want accepted", entry, err)
		}
	}

	refused := map[string]string{
		"GOOGLE_MAPS_API_KEY=x": "GOOGLE_MAPS_API_KEY",
		"MCP_HEADER_=x":         "MCP_HEADER_",
		"NOEQUALS":              "NOEQUALS",
		"MCP_BEARER_TOKEN":      "MCP_BEARER_TOKEN",
		"MCP_HEADER_X_KEY":      "MCP_HEADER_X_KEY",
	}
	for entry, key := range refused {
		err := RefuseIgnoredRemoteEnv("maps", remote("MCP_BEARER_TOKEN=x", entry))
		ignored, ok := errors.AsType[*RemoteEnvIgnoredError](err)
		if !ok {
			t.Fatalf("%s: err = %v, want *RemoteEnvIgnoredError", entry, err)
		}
		if ignored.Server != "maps" || ignored.Key != key {
			t.Errorf("%s: got server %q key %q, want maps %q", entry, ignored.Server, ignored.Key, key)
		}
		if !strings.Contains(err.Error(), "MCP_HEADER_X_GOOG_API_KEY is sent as X-Goog-Api-Key") {
			t.Errorf("%s: message %q does not show the header convention", entry, err)
		}
	}

	stdio := ManagedServer{Command: "maps-server", Env: []string{"GOOGLE_MAPS_API_KEY=x"}}
	if err := RefuseIgnoredRemoteEnv("maps", stdio); err != nil {
		t.Errorf("stdio server: %v, want nil: a process reads its whole environment", err)
	}
}

func TestRemoteEnvIgnoredErrorWording(t *testing.T) {
	t.Parallel()
	err := &RemoteEnvIgnoredError{Server: "maps", Key: "GOOGLE_MAPS_API_KEY"}
	want := `MCP server "maps" is remote, so GOOGLE_MAPS_API_KEY would never be sent. ` +
		`A remote server reads only MCP_HEADER_<NAME> (sent as the HTTP header NAME, with "_" as "-": ` +
		`MCP_HEADER_X_GOOG_API_KEY is sent as X-Goog-Api-Key), MCP_BEARER_TOKEN and the MCP_OAUTH_* settings.`
	if err.Error() != want {
		t.Fatalf("Error() =\n%s\nwant\n%s", err.Error(), want)
	}
}
