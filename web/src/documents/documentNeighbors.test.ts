import { afterEach, expect, it, vi } from 'vitest';
import { fetchNeighbors } from './documentNeighbors';
import { readDocumentQuery } from './documentRoute';

afterEach(() => {
  vi.unstubAllGlobals();
});

/** answer stubs the neighbours route with one answer and records every request. */
function answer(body: unknown, status = 200): URL[] {
  const calls: URL[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string) => {
      calls.push(new URL(input, 'http://test'));
      return Promise.resolve(new Response(JSON.stringify(body), { status }));
    }),
  );
  return calls;
}

const neighbors = (search: string) =>
  fetchNeighbors('d25', readDocumentQuery(search), new AbortController().signal);

it('asks the server once, with the whole list query, and finds each neighbour its page', async () => {
  const calls = answer({ position: 25, previous: 'd24', next: 'd26' });
  expect(await neighbors('inbox=true&file_type=code&q=Cedar&limit=25&sort=file_name')).toEqual({
    previous: { id: 'd24', offset: 0 },
    next: { id: 'd26', offset: 25 },
  });
  expect(calls).toHaveLength(1);
  const [url] = calls;
  expect(url?.pathname).toBe('/api/documents/d25/neighbors');
  expect(Object.fromEntries(url?.searchParams ?? [])).toMatchObject({
    inbox: 'true',
    file_type: 'code',
    q: 'Cedar',
    sort: 'file_name',
    offset: '0',
    limit: '25',
  });
});

it('keeps the page of a neighbour that stays on it, and steps by the limit from the address', async () => {
  answer({ position: 32, previous: 'd31', next: 'd33' });
  expect(await neighbors('limit=25&offset=8')).toEqual({
    previous: { id: 'd31', offset: 8 },
    next: { id: 'd33', offset: 33 },
  });
  answer({ position: 0, next: 'd1' });
  expect(await neighbors('limit=50&offset=50')).toEqual({ next: { id: 'd1', offset: 0 } });
});

it('gives no neighbours when the list no longer holds the document', async () => {
  const calls = answer({});
  expect(await neighbors('limit=25&offset=975')).toEqual({});
  expect(calls).toHaveLength(1);
});

it.each([
  ['a server error', { error: 'internal' }, 500],
  ['a neighbour without a position', { next: 'd26' }, 200],
  ['a position that is no place', { position: -1, next: 'd26' }, 200],
  ['an answer that is no object', null, 200],
])('fails on %s instead of reading it as the end of the list', async (_, body, status) => {
  answer(body, status);
  await expect(neighbors('limit=25')).rejects.toThrow();
});
