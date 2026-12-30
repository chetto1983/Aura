import { fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { vi } from 'vitest';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { DocumentDetail } from './DocumentDetail';
import DocumentsSurface from './DocumentsSurface';
import './DocumentsWorkspace';
import type {
  CustomField,
  DocumentDetail as Detail,
  DocumentRow,
  DocumentsPage,
  FieldValue,
  Label,
} from './documentsApi';

// jsdom has no canvas and no worker: a PDF's paper opens and stays on its kept picture.
vi.mock('./pdfView', () => ({
  showPdf: vi.fn(() => ({ fit: () => undefined, close: () => undefined })),
}));

// The documents API as the view's tests see it: two invoices, the operator's lists, and a server
// that records what the view asks for.

export const LABELS: Readonly<Record<string, readonly Partial<Label>[]>> = {
  type: [
    {
      id: 't-fattura',
      kind: 'type',
      name: 'Fattura',
      match_algorithm: 'any',
      match_pattern: 'FATTURA',
      case_insensitive: true,
    },
    { id: 't-contratto', kind: 'type', name: 'Contratto', match_algorithm: 'none' },
  ],
  counterparty: [
    { id: 'c-gialli', kind: 'counterparty', name: 'Gialli Import' },
    { id: 'c-rossi', kind: 'counterparty', name: 'Rossi SRL' },
  ],
  tag: [{ id: 'g-ricambi', kind: 'tag', name: 'ricambi' }],
};

export const CUSTOM_FIELDS: readonly CustomField[] = [
  { id: 'cf-numero', name: 'Numero fattura', data_type: 'text' },
  { id: 'cf-stato', name: 'Stato', data_type: 'select', options: ['aperta', 'pagata'] },
];

function row(
  id: string,
  fileName: string,
  values: DocumentRow['values'],
  needsReview: boolean,
): DocumentRow {
  return {
    id,
    source_key: `chat/${fileName}`,
    file_name: fileName,
    size_bytes: 1024,
    indexed_at: '2026-10-18 10:00:00.000',
    record_id: values.length > 0 ? `r-${id}` : undefined,
    values,
    needs_review: needsReview,
    fill: 'filled',
    ...(needsReview || values.length === 0 ? {} : { reviewed_at: '2026-10-18T11:00:00Z' }),
  } as DocumentRow;
}

const value = (field: string, key: string, setBy: string, evidence?: string): FieldValue => ({
  field,
  value_key: key,
  set_by: setBy,
  accepted: false,
  set_at: '2026-10-18T10:00:00Z',
  ...(evidence === undefined ? {} : { evidence }),
});

export const PAGE: DocumentsPage = {
  rows: [
    row(
      'd1',
      'fattura_2026_031.pdf',
      [
        value('type', 't-fattura', 'operator'),
        value('counterparty', 'c-gialli', 'operator'),
        value('document_date', '2026-03-27', 'operator'),
        value('tag', 'g-ricambi', 'operator'),
      ],
      false,
    ),
    row(
      'd2',
      'fattura_2026_044.pdf',
      [
        value('type', 't-fattura', 'rule:t-fattura'),
        value('document_date', '2026-04-14', 'extractor'),
      ],
      true,
    ),
  ],
  total: 24,
  facets: {
    type: { 't-fattura': 20 },
    counterparty: { 'c-gialli': 9, 'c-rossi': 6 },
    tags: { 'g-ricambi': 4 },
    unassigned: { type: 4, counterparty: 3, tags: 20 },
  },
};

/** The documents as the detail reads them now: the second invoice has gained a counterparty the
 * extractor read since the list was loaded, and a delivery note waits next in the review list. */
export const DETAILS: Readonly<Record<string, Detail>> = {
  d2: {
    ...row(
      'd2',
      'fattura_2026_044.pdf',
      [
        value('type', 't-fattura', 'rule:t-fattura', 'any "FATTURA"'),
        value('counterparty', 'c-gialli', 'extractor', 'Cliente | Gialli Import'),
        value('document_date', '2026-04-14', 'extractor', 'Data emissione | 14/04/2026'),
        value('tag', 'g-ricambi', 'operator'),
      ],
      true,
    ),
    rejections: [],
    duplicates: [{ id: 'd9', file_name: 'fattura_2026_044 copia.pdf', older: true }],
    history: [
      {
        field: 'type',
        value_key: 't-fattura',
        action: 'set',
        actor: 'rule:t-fattura',
        at: '2026-10-18T10:00:00Z',
      },
      {
        field: 'tag',
        value_key: 'g-ricambi',
        action: 'set',
        actor: 'operator',
        at: '2026-10-18T10:05:00Z',
      },
    ],
  },
  d3: {
    ...row(
      'd3',
      'ddt_2026_118.pdf',
      [value('counterparty', 'new:Verdi SpA', 'extractor', 'Fornitore | Verdi SpA')],
      true,
    ),
    rejections: [],
    duplicates: [],
    history: [],
  },
  /** A letter filled in part: the rest is what Aura was not sure of. */
  d4: {
    ...row('d4', 'lettera_2026_007.pdf', [value('document_date', '2026-05-02', 'extractor')], true),
    guesses: [
      value('type', 't-contratto', 'classifier'),
      value('type', 'new:Lettera', 'classifier'),
      value('counterparty', 'new:Verdi SpA', 'extractor'),
      value('document_date', '2026-05-02', 'extractor'),
      value('tag', 'g-ricambi', 'classifier'),
    ],
    rejections: [],
    duplicates: [],
    history: [
      {
        field: 'document_date',
        value_key: '2026-05-02',
        action: 'set',
        actor: 'extractor',
        at: '2026-10-18T10:00:00Z',
      },
      {
        field: 'tag',
        value_key: 'g-ricambi',
        action: 'set',
        actor: 'classifier',
        at: '2026-10-18T10:01:00Z',
      },
      {
        field: 'tag',
        value_key: 'g-ricambi',
        action: 'removed',
        actor: 'extractor',
        at: '2026-10-18T10:02:00Z',
      },
      {
        field: 'type',
        value_key: 't-contratto',
        action: 'set',
        actor: 'llm',
        at: '2026-10-18T10:03:00Z',
      },
    ],
  },
  /** The same bytes as d2, uploaded after it: its copy is not older, so it does not warn. */
  d9: {
    ...row('d9', 'fattura_2026_044 copia.pdf', [], true),
    rejections: [],
    duplicates: [{ id: 'd2', file_name: 'fattura_2026_044.pdf', older: false }],
    history: [],
  },
};

/** The similar documents the detail's tab lists: d2 ranks d3 and d1, every other one none. */
const SIMILAR: Readonly<Record<string, unknown>> = {
  d2: {
    documents: [
      { id: 'd3', file_name: 'ddt_2026_118.pdf' },
      { id: 'd1', file_name: 'fattura_2026_031.pdf' },
    ],
    legs: 'dense',
  },
  d3: { documents: [], legs: 'lexical' },
};

export function urlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input;
  if (input instanceof URL) return input.href;
  return input.url;
}

/** A response the bulk route gives, in order; the last one repeats. */
export interface BulkAnswer {
  readonly status: number;
  readonly body: unknown;
}

/** One write the detail sent: a PATCH of a document, its review, or a new label. */
export interface Write {
  readonly method: string;
  readonly path: string;
  readonly body: unknown;
}

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

/** counted is a list's answer as the server gives it for the counts the request asked: a count it
 * did not ask for is absent. ignoreCounts answers in full, as a server that predates them. */
function counted(page: DocumentsPage, counts: string | null, ignoreCounts: boolean) {
  if (ignoreCounts || counts === null || counts === 'facets') return json(page);
  if (counts === 'total') return json({ rows: page.rows, total: page.total });
  if (counts === 'only') return json({ rows: [], total: page.total });
  if (counts === 'none') return json({ rows: page.rows });
  return json({ error: 'invalid_query' }, 400);
}

/** The header of the stub's own list request, which no test counts. */
const INTERNAL = 'x-stub-internal';

/** neighborsIn answers where id stands in the list the same query reads, as whatever answers the
 * list now does: a test that replaces the list moves the neighbours with it. */
async function neighborsIn(url: URL, id: string): Promise<Response> {
  const list = new URL(`/api/documents${url.search}`, url);
  list.searchParams.set('counts', 'none');
  const { rows } = (await (await fetch(list.href, { headers: { [INTERNAL]: '1' } })).json()) as {
    rows: readonly DocumentRow[];
  };
  // The stub's list is the whole list whatever its offset, so an index in it is the position.
  const position = rows.findIndex((row) => row.id === id);
  if (position < 0) return json({});
  return json({ position, previous: rows[position - 1]?.id, next: rows[position + 1]?.id });
}

/** labelReads counts the times the page has asked for a list of names. */
export const labelReads = () =>
  vi.mocked(fetch).mock.calls.filter(([input]) => urlOf(input).includes('/api/documents/labels?'))
    .length;

/** gate holds the list requests a test names until it opens them again, or answers them 503. */
export function gate(holds: (params: URLSearchParams) => boolean) {
  const original = fetch;
  let release: () => void = () => undefined;
  let held = Promise.resolve();
  let failing = false;
  const state = {
    close() {
      held = new Promise((resolve) => {
        release = resolve;
      });
    },
    open() {
      release();
    },
    fail(on: boolean) {
      failing = on;
    },
  };
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(urlOf(input), 'http://cockpit.test');
      // The server records the request at once, and answers it once the gate opens.
      const answer = original(input, init);
      if (url.pathname === '/api/documents' && holds(url.searchParams)) {
        await held;
        if (failing) return new Response('{}', { status: 503 });
      }
      return answer;
    }),
  );
  return state;
}

/** stubServer answers the documents API, records every list request's query, every bulk
 * request's body and every other write, answers the bulk route with the given responses in turn,
 * and every other write with refuse when one is given. A list answers library.page, which a test
 * may replace, shaped by the request's counts unless library.ignoreCounts. */
export function stubServer(
  bulk: readonly BulkAnswer[] = [{ status: 200, body: { applied: 1 } }],
  refuse?: BulkAnswer,
) {
  const lists: URLSearchParams[] = [];
  const posts: unknown[] = [];
  const writes: Write[] = [];
  const notes = [{ id: 'n1', text: '<b>x</b>', author: 'operator', at: '2026-12-05T09:00:00Z' }];
  const trash = [...TRASH];
  const library: { page: DocumentsPage; ignoreCounts: boolean } = {
    page: PAGE,
    ignoreCounts: false,
  };
  const fill = { before: 0, needs_company: false };
  // The side column's numbers, the strip and the files being taken in: what the page asks beside
  // its list, kept out of `lists`.
  const page = {
    asides: [] as URLSearchParams[],
    views: [] as unknown[],
    ingestion: null as unknown,
    toCheck: { rows: [] as readonly DocumentRow[], total: 0 },
    /** The document an uploaded file has become, once the test says it has one. */
    taken: (_sourceKey: string): DocumentRow | undefined => undefined,
    uploadFails: false,
  };
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(urlOf(input), 'http://cockpit.test');
      const method = init?.method ?? 'GET';
      if (url.pathname === '/api/me')
        return json({ identity_id: 'documents-test', capabilities: [] });
      if (url.pathname === '/api/documents/ingestion') return json({ indexing: page.ingestion });
      if (url.pathname === '/api/documents/fill' && method === 'GET') return json(fill);
      if (url.pathname === '/api/documents/views' && method === 'GET')
        return json({ views: page.views });
      if (url.pathname === '/api/filemanager/upload') {
        if (page.uploadFails) return json({ error: 'Store unavailable' }, 503);
        const sent = init?.body as FormData;
        const file = sent.get('file') as File;
        return json({ id: `${url.searchParams.get('id') ?? ''}${file.name}` });
      }
      const body = typeof init?.body === 'string' ? (JSON.parse(init.body) as unknown) : undefined;
      const noted = /^\/api\/documents\/d2\/notes(?:\/([^/]+))?$/.exec(url.pathname);
      if (noted !== null) {
        if (method !== 'GET') writes.push({ method, path: url.pathname, body });
        if (method === 'POST') {
          const note = {
            ...(body as { text: string }),
            id: 'n2',
            author: 'operator',
            at: '2026-12-05T10:00:00Z',
          };
          notes.unshift(note);
          return json({ note }, 201);
        }
        if (method === 'DELETE')
          notes.splice(
            notes.findIndex((note) => note.id === noted[1]),
            1,
          );
        return method === 'GET' ? json({ notes }) : json({ ok: true });
      }
      const trashAnswer = trashRoute(trash, method, url.pathname, library.page.rows);
      if (trashAnswer !== undefined) {
        if (method !== 'GET') writes.push({ method, path: url.pathname, body });
        return trashAnswer;
      }
      if (url.pathname === '/api/documents/bulk') {
        posts.push(body);
        const answer = bulk[Math.min(posts.length, bulk.length) - 1] ?? { status: 200, body: {} };
        return json(answer.body, answer.status);
      }
      if (method !== 'GET') {
        writes.push({ method, path: url.pathname, body });
        if (refuse !== undefined) return json(refuse.body, refuse.status);
        if (url.pathname.startsWith('/api/documents/labels') && method !== 'DELETE') {
          return json({ label: { id: 'c-verdi', ...(body as object) }, suggested: 3 });
        }
        if (url.pathname.startsWith('/api/documents/custom-fields') && method !== 'DELETE') {
          return json({ id: 'cf-new', ...(body as object) });
        }
        if (url.pathname.endsWith('/review')) return json({ ok: true, confirmed: true });
        return json({ ok: true });
      }
      if (url.pathname === '/api/documents/labels') {
        return json({ labels: LABELS[url.searchParams.get('kind') ?? ''] ?? [] });
      }
      if (url.pathname === '/api/documents/custom-fields') return json({ fields: CUSTOM_FIELDS });
      const placed = /^\/api\/documents\/([^/]+)\/neighbors$/.exec(url.pathname)?.[1];
      if (placed !== undefined) return neighborsIn(url, placed);
      const similar = /^\/api\/documents\/([^/]+)\/similar$/.exec(url.pathname)?.[1];
      if (similar !== undefined) return json(SIMILAR[similar] ?? { documents: [], legs: 'dense' });
      if (url.pathname.startsWith('/api/documents/')) {
        const id = url.pathname.slice('/api/documents/'.length);
        return id in DETAILS ? json(DETAILS[id]) : json({ error: 'not_found' }, 404);
      }
      if (url.pathname !== '/api/documents') return json({ error: 'not_found' }, 404);
      const asked = url.searchParams;
      const keys = asked.getAll('source_key');
      if (keys.length > 0) {
        page.asides.push(asked);
        return json({ rows: keys.flatMap((key) => page.taken(key) ?? []) });
      }
      const strip = asked.get('inbox') === 'true' && asked.get('limit') === '8';
      if (strip || (asked.get('counts') === 'only' && !asked.has('custom'))) {
        page.asides.push(asked);
        if (strip) return json(page.toCheck);
        return json({ rows: [], total: library.page.total });
      }
      const internal = new Headers(init?.headers).has(INTERNAL);
      if (!internal) lists.push(asked);
      return counted(library.page, url.searchParams.get('counts'), library.ignoreCounts);
    }),
  );
  return Object.assign(page, { lists, posts, writes, trash, library, fill });
}

/** The trash the stub starts with: "occupato" was deleted from a name another file holds now. */
const TRASH = [
  {
    record_id: 'r-libero',
    file_name: 'preventivo.pdf',
    original_key: 'clienti/preventivo.pdf',
    trashed_at: '2026-12-01T09:00:00Z',
    purge_after: '2026-12-31T09:00:00Z',
  },
  {
    record_id: 'r-occupato',
    file_name: 'listino.pdf',
    original_key: 'clienti/listino.pdf',
    trashed_at: '2026-11-30T09:00:00Z',
    purge_after: '2026-12-30T09:00:00Z',
  },
];

type Trashed = (typeof TRASH)[number];

function trashRoute(
  trash: Trashed[],
  method: string,
  path: string,
  rows: readonly DocumentRow[],
): Promise<Response> | undefined {
  if (path === '/api/documents/trash' && method === 'GET') return json({ documents: trash });
  const trashed = /^\/api\/documents\/([^/]+)\/trash$/.exec(path)?.[1];
  if (trashed !== undefined && method === 'POST') {
    const doc = {
      record_id: `r-${trashed}`,
      file_name: `${trashed}.pdf`,
      original_key: rows.find((row) => row.id === trashed)?.source_key ?? `archivio/${trashed}.pdf`,
      trashed_at: '2026-12-05T10:00:00Z',
      purge_after: '2027-01-04T10:00:00Z',
    };
    trash.unshift(doc);
    return json({ trashed: doc });
  }
  const entry = /^\/api\/documents\/trash\/([^/]+)(\/restore)?$/.exec(path);
  if (entry === null) return undefined;
  const at = trash.findIndex((doc) => doc.record_id === entry[1]);
  if (at < 0) return json({ error: 'not_found' }, 404);
  if (entry[2] !== undefined && entry[1] === 'r-occupato')
    return json({ error: 'conflict', message: 'another file now holds that name' }, 409);
  const [doc] = trash.splice(at, 1);
  return entry[2] === undefined ? json({ ok: true }) : json({ source_key: doc?.original_key });
}

function newClient(retry: number | false) {
  return new QueryClient({ defaultOptions: { queries: { retry, retryDelay: 1 } } });
}

/** A client that knows the caller, as the cockpit's does: PasswordChangeGate has read /api/me
 *  before any page mounts. */
export function documentsClient(retry: number | false = false) {
  const client = newClient(retry);
  client.setQueryData(['me'], { identity_id: 'documents-test', capabilities: [] });
  return client;
}

/** renderDocuments opens the cockpit's documents; retry is what the app's query client retries,
 * which a query that sets its own retry must not follow. */
export function renderDocuments(path = '/documents/library', retry: number | false = false) {
  const onAskAura = vi.fn();
  const router = createMemoryRouter(
    [{ path: '/documents/*', element: <DocumentsSurface onAskAura={onAskAura} /> }],
    { initialEntries: [path] },
  );
  const client = documentsClient(retry);
  const view = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { ...view, router, client, onAskAura };
}

/** renderDetail opens one document's detail on its own, with the callbacks it reports to. */
export function renderDetail(id: string) {
  const onClose = vi.fn();
  const onOpen = vi.fn();
  const onRenamed = vi.fn();
  const onTrashed = vi.fn();
  const client = newClient(false);
  const router = createMemoryRouter(
    [
      {
        path: '/documents/document/:id',
        element: (
          <DocumentDetail
            id={id}
            onClose={onClose}
            onOpen={onOpen}
            onRenamed={onRenamed}
            onTrashed={onTrashed}
          />
        ),
      },
    ],
    { initialEntries: [`/documents/document/${id}`] },
  );
  const view = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { onClose, onOpen, onTrashed, client, router, ...view };
}

/** openViewMenu opens the toolbar's one more button, as a keyboard does. */
export async function openViewMenu() {
  const more = await screen.findByRole('button', { name: /^(Altre opzioni|More options)$/ });
  fireEvent.keyDown(more, { key: 'Enter' });
  return screen.findByRole('menu');
}

/** startSelecting turns the list's selection mode on, from that menu. */
export async function startSelecting() {
  const menu = await openViewMenu();
  fireEvent.click(within(menu).getByRole('menuitem', { name: /^(Seleziona|Select)$/ }));
}
