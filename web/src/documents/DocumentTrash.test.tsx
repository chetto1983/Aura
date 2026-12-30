import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { renderDetail, renderDocuments, stubServer } from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it('the detail moves its document to the trash at once and hands the entry on', async () => {
  const server = stubServer();
  const { onTrashed } = renderDetail('d2');
  await screen.findByRole('heading', { name: 'fattura_2026_044' });
  fireEvent.click(screen.getByRole('button', { name: 'Sposta nel cestino' }));
  await waitFor(() => {
    expect(onTrashed).toHaveBeenCalledWith(expect.objectContaining({ record_id: 'r-d2' }));
  });
  expect(server.writes).toContainEqual(
    expect.objectContaining({ method: 'POST', path: '/api/documents/d2/trash' }),
  );
});

it('a delete from the page offers the undo, which restores the document', async () => {
  const server = stubServer();
  const { router } = renderDocuments('/documents/document/d2?from=%2Fdocuments%2Flibrary');
  await screen.findByRole('heading', { name: 'fattura_2026_044' });
  fireEvent.click(screen.getByRole('button', { name: 'Sposta nel cestino' }));
  const toast = await screen.findByText('«d2.pdf» spostato nel cestino.');
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/documents/library');
  });
  fireEvent.click(
    within(toast.closest('div') ?? document.body).getByRole('button', { name: 'Annulla' }),
  );
  expect(
    await screen.findByText('«d2.pdf» è tornato. Rientra nella ricerca in pochi secondi.'),
  ).toBeTruthy();
  expect(server.writes).toContainEqual(
    expect.objectContaining({ method: 'POST', path: '/api/documents/trash/r-d2/restore' }),
  );
});

it('the trash lists, restores, refuses a taken name, and purges only after the confirmation', async () => {
  const server = stubServer();
  renderDocuments('/documents/trash');
  const list = await screen.findByRole('list', { name: 'Cestino' });
  expect(await within(list).findByText('preventivo.pdf')).toBeTruthy();
  // Where a file was kept is a key with internal ids: no line says it.
  expect(list.textContent).not.toContain('clienti/');

  fireEvent.click(within(list).getByRole('button', { name: 'Ripristina listino.pdf' }));
  expect(
    await screen.findByText(
      'Ora c’è un altro file che si chiama «listino.pdf»: rinominalo in File, poi ripristina questo.',
    ),
  ).toBeTruthy();

  fireEvent.click(within(list).getByRole('button', { name: 'Elimina per sempre listino.pdf' }));
  const dialog = await screen.findByRole('dialog', { name: 'Eliminare «listino.pdf» per sempre?' });
  expect(server.writes.some((w) => w.method === 'DELETE')).toBe(false);
  fireEvent.click(within(dialog).getByRole('button', { name: 'Elimina per sempre' }));
  await waitFor(() => {
    expect(within(list).queryByText('listino.pdf')).toBeNull();
  });
  // The refused restore's message does not outlive a later action that worked.
  expect(screen.queryByRole('alert')).toBeNull();
  expect(server.writes).toContainEqual(
    expect.objectContaining({ method: 'DELETE', path: '/api/documents/trash/r-occupato' }),
  );

  fireEvent.click(within(list).getByRole('button', { name: 'Ripristina preventivo.pdf' }));
  await waitFor(() => {
    expect(within(list).queryByText('preventivo.pdf')).toBeNull();
  });
  expect(await screen.findByText('Il cestino è vuoto.')).toBeTruthy();
});

it('a trash that fails says so in words, never with the server’s text', async () => {
  stubServer();
  renderDocuments('/documents/trash');
  const list = await screen.findByRole('list', { name: 'Cestino' });
  await within(list).findByText('preventivo.pdf');
  const original = fetch;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
      (init?.method ?? 'GET') === 'GET'
        ? original(input, init)
        : Promise.resolve(
            new Response('{"error":"internal","message":"s3: NoSuchKey uploads/9f/x.pdf"}', {
              status: 500,
            }),
          ),
    ),
  );
  fireEvent.click(within(list).getByRole('button', { name: 'Ripristina preventivo.pdf' }));
  expect((await screen.findByRole('alert')).textContent).toBe('Non ci sono riuscita. Riprova.');
});

it('the undo offer leaves after its window', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  stubServer();
  renderDocuments('/documents/document/d2?from=%2Fdocuments%2Flibrary');
  await screen.findByRole('heading', { name: 'fattura_2026_044' });
  fireEvent.click(screen.getByRole('button', { name: 'Sposta nel cestino' }));
  await screen.findByText('«d2.pdf» spostato nel cestino.');
  await act(async () => {
    await vi.advanceTimersByTimeAsync(9_000);
  });
  expect(screen.getByText('«d2.pdf» spostato nel cestino.')).toBeTruthy();
  await act(async () => {
    await vi.advanceTimersByTimeAsync(1_000);
  });
  expect(screen.queryByText('«d2.pdf» spostato nel cestino.')).toBeNull();
});

it('leaves after its window also when "Annulla" was tapped with the focus on it', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  stubServer();
  renderDocuments('/documents/document/d2?from=%2Fdocuments%2Flibrary');
  await screen.findByRole('heading', { name: 'fattura_2026_044' });
  fireEvent.click(screen.getByRole('button', { name: 'Sposta nel cestino' }));
  const undo = await screen.findByRole('button', { name: 'Annulla' });
  act(() => {
    undo.focus();
  });
  fireEvent.click(undo);
  await screen.findByText(/è tornato/);
  await act(async () => {
    await vi.advanceTimersByTimeAsync(10_000);
  });
  expect(screen.queryByText(/è tornato/)).toBeNull();
});
