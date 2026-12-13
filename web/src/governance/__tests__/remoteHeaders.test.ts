import { describe, expect, it } from 'vitest';
import { classifyRemoteKey, headerKey, headerNameOf, isValidHeaderName } from '../remoteHeaders';

describe('remoteHeaders', () => {
  it('stores a header under its name as typed', () => {
    expect(headerKey('X-Goog-Api-Key')).toBe('MCP_HEADER_X-Goog-Api-Key');
  });

  it('reads the header name a stored key is sent as', () => {
    expect(headerNameOf('MCP_HEADER_X_GOOG_API_KEY')).toBe('X-GOOG-API-KEY');
    expect(headerNameOf('MCP_HEADER_X-Goog-Api-Key')).toBe('X-Goog-Api-Key');
    expect(headerNameOf('MCP_HEADER_')).toBeNull();
    expect(headerNameOf('MCP_BEARER_TOKEN')).toBeNull();
  });

  it('accepts only an HTTP field name without an underscore', () => {
    expect(isValidHeaderName('X-Goog-Api-Key')).toBe(true);
    for (const name of ['', 'X Goog', 'X:Goog', 'X_Goog']) {
      expect(isValidHeaderName(name)).toBe(false);
    }
  });

  it('classifies a key by what a remote server does with it', () => {
    expect(classifyRemoteKey('MCP_BEARER_TOKEN')).toBe('bearer');
    expect(classifyRemoteKey('MCP_OAUTH_SCOPES')).toBe('oauth');
    expect(classifyRemoteKey('MCP_HEADER_X-K')).toBe('header');
    expect(classifyRemoteKey('GOOGLE_MAPS_API_KEY')).toBe('ignored');
    expect(classifyRemoteKey('MCP_HEADER_X Goog')).toBe('ignored');
    expect(classifyRemoteKey('MCP_OAUTH_CLIENTID')).toBe('ignored');
  });
});
