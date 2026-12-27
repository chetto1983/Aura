package main

import (
	"os"
	"strings"

	"github.com/chetto1983/aura/internal/mcpresource"
)

const defaultOAuthScope = "mcp:tools"

func oauthResourceConfigFromEnv() mcpresource.Config {
	home := mcpresource.NewIssuer(
		envOrDefault("MCP_OAUTH_ISSUER", "http://localhost:9080"),
		os.Getenv("MCP_OAUTH_JWKS_URL"),
	)
	// The home issuer has its own variable because it is the one advertised first and the one
	// whose subjects keep their database name unchanged.
	trusted := mcpresource.ParseIssuers(os.Getenv("MCP_OAUTH_TRUSTED_ISSUERS"))
	audiences := splitAudiences(envOrDefault("MCP_OAUTH_RESOURCE", "http://localhost:8096/mcp/"))
	return mcpresource.Config{
		Issuers:   append([]mcpresource.Issuer{home}, trusted...),
		Resource:  audiences[0],
		Audiences: audiences,
		Scope:     envOrDefault("MCP_OAUTH_SCOPE", defaultOAuthScope),
	}
}

// splitAudiences reads MCP_OAUTH_RESOURCE as a comma-separated list so one server
// can answer to the several names it is reachable under. The FIRST entry is
// canonical and the only one advertised; the rest are merely accepted. Always
// returns at least one element, so callers need no emptiness check.
func splitAudiences(raw string) []string {
	audiences := make([]string, 0, 2)
	for part := range strings.SplitSeq(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			audiences = append(audiences, trimmed)
		}
	}
	if len(audiences) == 0 {
		return []string{"http://localhost:8096/mcp/"}
	}
	return audiences
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
