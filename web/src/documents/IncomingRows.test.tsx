import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DocumentRow } from './documentsApi';
import { renderDocuments, stubServer } from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});
afterEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

/** The row's own button, not the cross beside it. */
const ROW = /^(?!Rimuovi).*scan0001/;

async function listed() {
  await screen.findByText('fattura_2026_031', { selector: '[data-title]' });
}

function upload(...names: string[]) {
  const input = document.querySelector<HTMLInputElement>('input[type="file"]');
  if (!input) throw new Error('no upload input');
  fireEvent.change(input, { target: { files: names.map((name) => new File(['x'], name)) } });
}

const rows = () => screen.queryByRole('region', { name: 'Appena caricati' });
const region = () => screen.findByRole('region', { name: 'Appena caricati' });

const value = (field: string, key: string) => ({
  field,
  value_key: key,
  set_by: 'classifier',
  accepted: false,
  set_at: '2026-12-30T10:00:00Z',
});

/** A document the ingest has made of an upload. */
const made =
  (id: string, extra: Partial<DocumentRow> = {}) =>
  (key: string): DocumentRow => ({
    id,
    source_key: key,
    file_name: 'scan0001.pdf',
    size_bytes: 1,
    indexed_at: '2026-12-30 10:00:00.000',
    values: [],
    needs_review: false,
    ...extra,
  });

async function takeIn(taken?: (key: string) => DocumentRow | undefined) {
  const server = stubServer();
  if (taken) server.taken = taken;
  const rendered = renderDocuments('/documents');
  await listed();
  upload('scan0001.pdf');
  return { server, ...rendered };
}

/** The indexer at rest after a run that stopped with errors. */
const idle = (observedAt: string) => ({
  status: 'ready',
  observed_at: observedAt,
  in_progress: 0,
  finished: 1,
  errors: 2,
});

const reread = (client: Awaited<ReturnType<typeof takeIn>>['client']) =>
  act(() => client.invalidateQueries({ queryKey: ['documents'] }));

describe('a file being taken in', () => {
  it('is read, then says what it was understood as', async () => {
    const { server, client } = await takeIn();
    const list = await region();
    expect(await within(list).findByText('Lo sto leggendo')).toBeTruthy();
    // A document the ingest has made and Aura has not read is still being read.
    server.taken = made('d-new');
    await reread(client);
    expect(within(list).getByText('Lo sto leggendo')).toBeTruthy();
    server.taken = made('d-new', {
      fill: 'filled',
      values: [
        value('type', 't-fattura'),
        value('counterparty', 'c-gialli'),
        value('document_date', '2026-03-24'),
      ],
    });
    await reread(client);
    expect(await within(list).findByText('Gialli Import')).toBeTruthy();
    expect(within(list).getByText('Fattura · 24 mar 2026')).toBeTruthy();
    expect(within(list).queryByText('Lo sto leggendo')).toBeNull();
  });

  it('asks whose it is when no one was recognised', async () => {
    await takeIn(made('d-new', { fill: 'filled', values: [value('type', 't-fattura')] }));
    const list = await region();
    expect(await within(list).findByText('Di chi è? Non l’ho riconosciuto')).toBeTruthy();
    expect(within(list).getByRole('button', { name: /Fattura.*scan0001/ })).toBeTruthy();
  });

  it('asks nothing of what is no paper', async () => {
    await takeIn(made('d-new', { fill: 'skipped' }));
    const list = await region();
    expect(await within(list).findByRole('button', { name: /^scan0001/ })).toBeTruthy();
    expect(within(list).queryByText(/Non l’ho riconosciuto|Lo sto leggendo/)).toBeNull();
  });

  it('says it failed, and tries again', async () => {
    const server = stubServer();
    server.uploadFails = true;
    renderDocuments('/documents');
    await listed();
    upload('scan0001.pdf');
    const list = await region();
    expect(await within(list).findByText('Caricamento fallito')).toBeTruthy();
    server.uploadFails = false;
    fireEvent.click(within(list).getByRole('button', { name: 'Riprova' }));
    expect(await within(list).findByText('Lo sto leggendo')).toBeTruthy();
  });

  it('asks for the file again after a reload in the middle of an upload', async () => {
    sessionStorage.setItem(
      'aura.documents.uploads.v1.documents-test',
      JSON.stringify([{ key: 'k', name: 'mezzo.pdf', folder: '/uploads/k/', status: 'uploading' }]),
    );
    stubServer();
    renderDocuments('/documents');
    const list = await region();
    expect(within(list).getByText('Seleziona di nuovo il file')).toBeTruthy();
    expect(within(list).getByLabelText('Scegli file')).toBeTruthy();
  });

  it('says nothing of failing until the file has its own record', async () => {
    const server = stubServer();
    server.ingestion = idle('2001-01-01T00:00:00Z');
    const { client } = renderDocuments('/documents');
    await listed();
    upload('chiusa.pdf', 'una.pdf', 'due.pdf');
    const list = await region();
    // A run that stopped with errors since the upload: it was for some file, not for these three.
    server.ingestion = idle('2001-01-01T00:05:00Z');
    await act(() => client.invalidateQueries({ queryKey: ['documents-ingestion'] }));
    await reread(client);
    expect(within(list).getAllByText('Lo sto leggendo')).toHaveLength(3);
    expect(within(list).queryByText(/non riesco/i)).toBeNull();

    server.taken = (key) => {
      const extra: Partial<DocumentRow> = key.endsWith('chiusa.pdf')
        ? { unreadable: 'password' }
        : { fill: 'filled', values: [value('counterparty', 'c-gialli')] };
      return made(`d-${key}`, { file_name: key.slice(key.lastIndexOf('/') + 1), ...extra })(key);
    };
    await reread(client);
    expect(await within(list).findByText('Ha una password, non riesco a leggerlo')).toBeTruthy();
    expect(within(list).getAllByText('Gialli Import')).toHaveLength(2);
    expect(within(list).getAllByText(/non riesco/i)).toHaveLength(1);
    expect(within(list).queryByText('Lo sto leggendo')).toBeNull();
  });

  it('goes by itself once its reason was seen and the page is left', async () => {
    const { router } = await takeIn(made('d-new', { unreadable: 'broken' }));
    await within(await region()).findByText('È rovinato, non riesco ad aprirlo');
    await act(() => router.navigate('/documents/trash'));
    await act(() => router.navigate('/documents'));
    await listed();
    expect(rows()).toBeNull();
  });

  it('reads a paper from before as done', async () => {
    await takeIn(made('d-new', { fill: 'before' }));
    const list = await region();
    expect(await within(list).findByRole('button', { name: /^scan0001/ })).toBeTruthy();
    expect(within(list).queryByText('Lo sto leggendo')).toBeNull();
  });

  it('says it is already there, and opens the other', async () => {
    // d2's detail has an older copy.
    await takeIn(made('d2', { fill: 'filled' }));
    const list = await region();
    const other = await within(list).findByRole('link', { name: 'fattura_2026_044 copia.pdf' });
    expect(other.getAttribute('href')).toContain('/documents/document/d9');
    expect(within(list).getByText('È già nell’archivio:')).toBeTruthy();
  });

  it('shows three of twenty, and the rest on request', async () => {
    stubServer();
    renderDocuments('/documents');
    await listed();
    upload(...Array.from({ length: 20 }, (_, index) => `f${String(index)}.pdf`));
    const list = await region();
    expect(within(list).getAllByRole('listitem')).toHaveLength(3);
    fireEvent.click(within(list).getByRole('button', { name: 'e altri 17' }));
    expect(within(list).getAllByRole('listitem')).toHaveLength(20);
  });

  it('opens a long queue fifty at a time', async () => {
    stubServer();
    renderDocuments('/documents');
    await listed();
    upload(...Array.from({ length: 120 }, (_, index) => `f${String(index)}.pdf`));
    const list = await region();
    fireEvent.click(within(list).getByRole('button', { name: 'e altri 117' }));
    expect(within(list).getAllByRole('listitem')).toHaveLength(53);
    fireEvent.click(within(list).getByRole('button', { name: 'e altri 67' }));
    expect(within(list).getAllByRole('listitem')).toHaveLength(103);
  });

  it('goes when it is opened', async () => {
    const { router } = await takeIn(made('d-new', { fill: 'skipped' }));
    fireEvent.click(await within(await region()).findByRole('button', { name: /^scan0001/ }));
    expect(router.state.location.pathname).toBe('/documents/document/d-new');
    await act(() => router.navigate(-1));
    await listed();
    expect(rows()).toBeNull();
  });

  it('goes when it is dismissed', async () => {
    await takeIn();
    fireEvent.click(
      await screen.findByRole('button', { name: 'Rimuovi dalla lista: scan0001.pdf' }),
    );
    expect(rows()).toBeNull();
  });

  it('stays when the page is left while it is still being read', async () => {
    const { router } = await takeIn();
    await screen.findByText('Lo sto leggendo');
    await act(() => router.navigate('/documents/trash'));
    await act(() => router.navigate('/documents'));
    expect(await screen.findByText('Lo sto leggendo')).toBeTruthy();
  });

  it('goes by itself once it was seen understood and the page is left', async () => {
    const { router } = await takeIn(made('d-new', { fill: 'skipped' }));
    await within(await region()).findByRole('button', { name: /^scan0001/ });
    await act(() => router.navigate('/documents/trash'));
    await act(() => router.navigate('/documents'));
    await listed();
    expect(rows()).toBeNull();
  });

  it('stays when it was understood while the tab was hidden', async () => {
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    const { router } = await takeIn(made('d-new', { fill: 'skipped' }));
    await within(await region()).findByRole('button', { name: /^scan0001/ });
    await act(() => router.navigate('/documents/trash'));
    await act(() => router.navigate('/documents'));
    expect(await within(await region()).findByRole('button', { name: /^scan0001/ })).toBeTruthy();
  });

  it('shows nothing of another person’s files', async () => {
    sessionStorage.setItem(
      'aura.documents.uploads.v1.someone-else',
      JSON.stringify([{ key: 'k', name: 'loro.pdf', folder: '/uploads/k/', status: 'waiting' }]),
    );
    stubServer();
    renderDocuments('/documents');
    await listed();
    expect(rows()).toBeNull();
    expect(screen.queryByText('loro.pdf')).toBeNull();
  });

  it('goes once its document is gone, and stays gone after a reload', async () => {
    const { server, client, unmount } = await takeIn(made('d-new', { fill: 'filled' }));
    await within(await region()).findByRole('button', { name: ROW });
    server.taken = () => undefined;
    await reread(client);
    await waitFor(() => {
      expect(rows()).toBeNull();
    });
    unmount();
    renderDocuments('/documents');
    await listed();
    expect(rows()).toBeNull();
  });

  it('goes after a reload when its document went meanwhile', async () => {
    const { server, unmount } = await takeIn(made('d-new'));
    await within(await region()).findByRole('button', { name: ROW });
    unmount();
    server.taken = () => undefined;
    renderDocuments('/documents');
    await waitFor(() => {
      expect(rows()).toBeNull();
    });
  });

  it('stays when the lookup fails', async () => {
    const { client } = await takeIn(made('d-new', { fill: 'filled' }));
    await within(await region()).findByRole('button', { name: ROW });
    const original = fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) =>
      typeof input === 'string' && input.includes('source_key')
        ? Promise.resolve(new Response('{}', { status: 503 }))
        : original(input, init),
    );
    await reread(client);
    expect(await within(await region()).findByRole('alert')).toBeTruthy();
    expect(within(await region()).getByRole('button', { name: ROW })).toBeTruthy();
  });

  it('stays while an older answer, from before it had a document, is on screen', async () => {
    const server = stubServer();
    renderDocuments('/documents');
    await listed();
    upload('a.pdf');
    const list = await region();
    await within(list).findByText('Lo sto leggendo');
    // The answer that knows a.pdf alone has no document for it, and stays cached.
    await waitFor(() => {
      expect(server.asides.some((params) => params.getAll('source_key').length === 1)).toBe(true);
    });
    server.taken = (key) => (key.endsWith('a.pdf') ? made('d-a')(key) : undefined);
    upload('b.pdf');
    await within(list).findByRole('button', { name: /^a/ });
    // With b.pdf dismissed the old key, and its old answer, come back while the new one is asked.
    const original = fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) =>
      typeof input === 'string' && input.includes('source_key')
        ? new Promise<Response>(() => undefined)
        : original(input, init),
    );
    fireEvent.click(within(list).getByRole('button', { name: 'Rimuovi dalla lista: b.pdf' }));
    await act(() => new Promise((resolve) => setTimeout(resolve, 50)));
    expect(within(list).getByRole('button', { name: 'Rimuovi dalla lista: a.pdf' })).toBeTruthy();
  });
});
