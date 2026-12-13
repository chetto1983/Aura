package mcp

import (
	"fmt"
	"strings"
)

// remote_env.go refuses an Env key a remote server would never use. A stdio server is a
// process and reads its whole environment; a streamable-HTTP server has no environment, and
// Aura reads only the keys below from its Env (httpAuthFromEnv, OAuthSettingsFromEnv). Any
// other key was saved, shown as a chip, and dropped: on 2026-12-13 the lab VM's Google Maps
// key sat under GOOGLE_MAPS_API_KEY for an afternoon while every call was refused. The check
// runs on the server being written, never in validateManagedServers, which validates every
// row on every write and would let one stale row block every unrelated write.

// The static-credential keys a remote server's Env carries.
const (
	envBearerToken  = "MCP_BEARER_TOKEN" //nolint:gosec // G101 false positive: env var NAME, not a credential
	envHeaderPrefix = "MCP_HEADER_"
)

// oauthEnvKeys are read by OAuthSettingsFromEnv, which trims the key; the bearer token and the
// headers are read by httpAuthFromEnv, which does not. Both skip an entry without "=".
var oauthEnvKeys = map[string]struct{}{
	envOAuthClientID:     {},
	envOAuthClientSecret: {},
	envOAuthScopes:       {},
	envOAuthAuthURL:      {},
	envOAuthTokenURL:     {},
	envOAuthRedirectURL:  {},
	envOAuthDisabled:     {},
}

// RemoteEnvIgnoredError names the key a remote server would never send.
type RemoteEnvIgnoredError struct {
	Server string
	Key    string
}

func (e *RemoteEnvIgnoredError) Error() string {
	return fmt.Sprintf("MCP server %q is remote, so %s would never be sent. "+
		`A remote server reads only MCP_HEADER_<NAME> (sent as the HTTP header NAME, with "_" as "-": `+
		"MCP_HEADER_X_GOOG_API_KEY is sent as X-Goog-Api-Key), MCP_BEARER_TOKEN and the MCP_OAUTH_* settings.",
		e.Server, e.Key)
}

// RefuseIgnoredRemoteEnv returns a *RemoteEnvIgnoredError for the first Env entry of a
// streamable-HTTP server that Aura would not read, and nil for any other server.
func RefuseIgnoredRemoteEnv(name string, server ManagedServer) error {
	if normalizedServerType(server) != ServerTypeStreamableHTTP {
		return nil
	}
	for _, entry := range server.Env {
		key, _, hasValue := strings.Cut(entry, "=")
		if !hasValue || !readsRemoteEnvKey(key) {
			return &RemoteEnvIgnoredError{Server: name, Key: key}
		}
	}
	return nil
}

func readsRemoteEnvKey(key string) bool {
	if header, ok := strings.CutPrefix(key, envHeaderPrefix); ok {
		return header != ""
	}
	if key == envBearerToken {
		return true
	}
	_, ok := oauthEnvKeys[strings.TrimSpace(key)]
	return ok
}
