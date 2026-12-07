import { afterEach, describe, expect, it, vi } from 'vitest';
import { getJSON, HttpError, httpErrorFrom, isTrue, sendJSON } from './json';

describe('isTrue', () => {
  it('accepts only the JSON boolean true', () => {
    expect(isTrue(true)).toBe(true);
    expect(isTrue(false)).toBe(false);
    expect(isTrue('true')).toBe(false);
    expect(isTrue(1)).toBe(false);
    expect(isTrue(null)).toBe(false);
  });
});

describe('httpErrorFrom body', () => {
  it('keeps the whole JSON body, fields the HttpError does not name included', async () => {
    const body = { error: 'verify_failed', step: 'smtp', reason: 'tls_failed' };
    const err = await httpErrorFrom(new Response(JSON.stringify(body), { status: 422 }));
    expect(err.body).toEqual(body);
  });

  it('has a null body when the response is not JSON', async () => {
    const err = await httpErrorFrom(new Response('<html>bad gateway</html>', { status: 502 }));
    expect(err.body).toBeNull();
  });
});

describe('httpErrorFrom', () => {
  it("keeps the server's sentence beside its code", async () => {
    const res = new Response(
      JSON.stringify({ error: 'invalid', message: 'a regex rule needs a pattern' }),
      { status: 400 },
    );
    const err = await httpErrorFrom(res);
    expect(err.status).toBe(400);
    expect(err.reason).toBe('invalid');
    expect(err.detail).toBe('a regex rule needs a pattern');
  });

  it('carries no sentence when the body has none', async () => {
    const err = await httpErrorFrom(new Response('<html>bad gateway</html>', { status: 502 }));
    expect(err.reason).toBe('');
    expect(err.detail).toBe('');
  });
});

describe('getJSON', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  // A failed read carries the server's code and sentence: the CRM surface tells a missing CRM
  // (503 crm_unavailable) from one that refused (422 crm_refused) by them, not by the status.
  it('throws the server code and message of a failed read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'crm_refused', message: 'Persona non trovata.' }), {
            status: 422,
          }),
        ),
      ),
    );
    const error: unknown = await getJSON('/api/crm/people/x').catch((caught: unknown) => caught);
    expect(error).toBeInstanceOf(HttpError);
    expect(error).toMatchObject({
      status: 422,
      reason: 'crm_refused',
      detail: 'Persona non trovata.',
    });
  });
});

describe('sendJSON', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('answers undefined for a 204, which has no body to parse', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
    );
    await expect(sendJSON('DELETE', '/api/crm/settings/fields/people/fo')).resolves.toBeUndefined();
  });
});
