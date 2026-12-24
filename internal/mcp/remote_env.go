package mcp

import (
	"fmt"
	"strings"

	"golang.org/x/net/http/httpguts"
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
	BearerTokenEnvKey = "MCP_BEARER_TOKEN" //nolint:gosec // G101 false positive: env var NAME, not a credential
	envHeaderPrefix   = "MCP_HEADER_"
)

// HeaderEnvKey is the Env key that sends the header name. A name with "_" is refused: a stored
// "_" is sent as "-" (httpAuthFromEnv), so the header would not go out as named.
func HeaderEnvKey(name string) (string, error) {
	if strings.Contains(name, "_") || !httpguts.ValidHeaderFieldName(name) {
		return "", fmt.Errorf("%q is not an HTTP header name: no space, colon or underscore", name)
	}
	return envHeaderPrefix + name, nil
}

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
	return fmt.Sprintf("MCP server %q is remote, so %s is never sent. "+
		`A remote server sends only HTTP headers (Strumenti → Connettori → "Modifica ambiente" → Header HTTP, `+
		`or aura mcp add --header "Name: value"), a Bearer token and the MCP_OAUTH_* settings, `+
		"and a header name is an HTTP field name, with no space or colon.",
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
	// A stored "_" is sent as "-" (httpAuthFromEnv), the shape rows written before headers were
	// named as typed still have.
	if header, ok := strings.CutPrefix(key, envHeaderPrefix); ok {
		return httpguts.ValidHeaderFieldName(strings.ReplaceAll(header, "_", "-"))
	}
	if key == BearerTokenEnvKey {
		return true
	}
	_, ok := oauthEnvKeys[strings.TrimSpace(key)]
	return ok
}

// HasOwnCredential reports whether a server's Env already holds a credential it sends: a header
// or a bearer token with a value.
func HasOwnCredential(env []string) bool {
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		if value != "" && (key == BearerTokenEnvKey || strings.HasPrefix(key, envHeaderPrefix)) {
			return true
		}
	}
	return false
}
