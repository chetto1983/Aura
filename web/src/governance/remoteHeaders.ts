// A remote (streamable_http) server has no process environment: Aura sends its stored env as
// HTTP headers (MCP_HEADER_<name>), a Bearer token and the OAuth settings, and nothing else
// (internal/mcp/remote_env.go). These helpers name a stored key the way the operator reads it.

const HEADER_PREFIX = 'MCP_HEADER_';
export const BEARER_KEY = 'MCP_BEARER_TOKEN';
const OAUTH_PREFIX = 'MCP_OAUTH_';

// RFC 9110 tchar without "_": a stored "_" is sent as "-", so a typed one would not go out as typed.
const HEADER_NAME = /^[!#$%&'*+\-.^`|~0-9A-Za-z]+$/;

export type RemoteKeyClass = 'header' | 'bearer' | 'oauth' | 'ignored';

export function headerKey(name: string): string {
  return HEADER_PREFIX + name;
}

/** The header a stored key is sent as, with "_" as "-"; null for any other key. */
export function headerNameOf(key: string): string | null {
  if (!key.startsWith(HEADER_PREFIX)) return null;
  const name = key.slice(HEADER_PREFIX.length).replaceAll('_', '-');
  return name === '' ? null : name;
}

export function isValidHeaderName(name: string): boolean {
  return HEADER_NAME.test(name);
}

export function classifyRemoteKey(key: string): RemoteKeyClass {
  if (key === BEARER_KEY) return 'bearer';
  if (key.startsWith(OAUTH_PREFIX)) return 'oauth';
  if (headerNameOf(key) !== null) return 'header';
  return 'ignored';
}
