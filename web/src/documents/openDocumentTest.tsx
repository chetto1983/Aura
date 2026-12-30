import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { expect, vi } from 'vitest';
import type { DocumentDetail, DocumentRow } from './documentsApi';
import { DETAILS, stubServer, urlOf } from './documentsTestServer';
import { mediaQueryList } from '@/test/mediaQuery';

// What the open document's specs share: papers that wait to be checked, their addresses, and the
// page's own buttons.

export const detail = (id: string): DocumentDetail => {
  const found = DETAILS[id];
  if (!found) throw new Error(`Missing document fixture ${id}`);
  return found;
};

/** waiting is a server whose papers to check are d2, d3 and d4: a confirmed one leaves the list. A
 * test may change what it holds of a document, or refuse a request. A new title moves the document to
 * another id, and nothing is left under the one it had. */
export function waiting() {
  const server = stubServer();
  const state = {
    rows: [detail('d2'), detail('d3'), detail('d4')] as readonly DocumentRow[],
    held: new Map<string, DocumentDetail>(),
    refuse: (_method: string, _path: string): number | undefined => undefined,
    /** The code a new title is refused with. */
    refuseTitle: undefined as string | undefined,
  };
  const left = new Set<string>();
  const publish = () => {
    server.library.page = {
      rows: state.rows,
      total: state.rows.length,
      facets: { type: {}, counterparty: {}, tags: {}, unassigned: {} },
    };
    server.toCheck = { rows: state.rows, total: state.rows.length };
  };
  publish();
  const original = fetch;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const { pathname } = new URL(urlOf(input), location.origin);
      const method = init?.method ?? 'GET';
      const status = state.refuse(method, pathname);
      if (status !== undefined)
        return Promise.resolve(Response.json({ error: 'refused' }, { status }));
      const id = pathname.split('/')[3] ?? '';
      if (left.has(id))
        return Promise.resolve(Response.json({ error: 'not_found' }, { status: 404 }));
      if (method === 'PUT' && pathname.endsWith('/title')) {
        const body = JSON.parse(init?.body as string) as { title: string };
        server.writes.push({ method, path: pathname, body });
        if (state.refuseTitle !== undefined)
          return Promise.resolve(Response.json({ error: state.refuseTitle }, { status: 400 }));
        const name = `${body.title}.pdf`;
        const renamed = {
          ...(state.held.get(id) ?? detail(id)),
          id: `${id}-bis`,
          file_name: name,
          source_key: `chat/${name}`,
        };
        left.add(id);
        state.held.set(renamed.id, renamed);
        state.rows = state.rows.map((row) => (row.id === id ? renamed : row));
        publish();
        return Promise.resolve(Response.json({ id: renamed.id, file_name: name }));
      }
      if (method === 'GET' && pathname === `/api/documents/${id}` && state.held.has(id))
        return Promise.resolve(Response.json(state.held.get(id)));
      if (method === 'POST' && pathname.endsWith('/review')) {
        state.rows = state.rows.filter((row) => row.id !== id);
        publish();
      }
      return original(input, init);
    }),
  );
  return Object.assign(state, { writes: server.writes, server, publish });
}

const query = (more = '') =>
  `file_type=documents&sort=-indexed_at&offset=0&limit=50&display=cards${more}`;
export const inbox = (id: string) =>
  `/documents/document/${id}?from=%2Fdocuments%2Finbox&inbox=true&${query()}`;
export const library = (id: string, more = '') =>
  `/documents/document/${id}?from=%2Fdocuments%2Flibrary&${query(more)}`;
export const onPhone = () => {
  vi.stubGlobal('matchMedia', (media: string) => mediaQueryList(media, true));
};

export const title = (name: string) => screen.findByRole('heading', { name }, { timeout: 10_000 });
export const button = (name: string | RegExp) => screen.getByRole('button', { name });
/** ready waits for the place in the list, without which the way on is not known. */
export const ready = (name: string) =>
  waitFor(() => {
    expect(button(name)).toHaveProperty('disabled', false);
  });
export async function openMore() {
  fireEvent.keyDown(button('Altro'), { key: 'Enter' });
  return screen.findByRole('menu');
}
export async function choose(name: string) {
  const menu = await openMore();
  fireEvent.click(within(menu).getByRole('menuitem', { name }));
}
