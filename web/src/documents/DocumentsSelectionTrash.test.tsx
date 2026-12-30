import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PAGE, renderDocuments, startSelecting, stubServer, urlOf } from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

type Server = ReturnType<typeof stubServer>;

const posted = (server: Server, end: string) =>
  server.writes.filter((w) => w.method === 'POST' && w.path.endsWith(end)).map((w) => w.path);

async function pick(...names: readonly string[]) {
  await screen.findByText('fattura_2026_031', { selector: '[data-title]' });
  await startSelecting();
  for (const name of names)
    fireEvent.click(await screen.findByRole('checkbox', { name: `Seleziona ${name}` }));
  return screen.getByRole('toolbar', { name: 'Modifica in blocco' });
}

const trash = (bar: HTMLElement) => {
  fireEvent.click(within(bar).getByRole('button', { name: 'Elimina' }));
};

describe('the picked documents go to the trash', () => {
  it('moves each one, leaves the mode, and brings them all back with one undo', async () => {
    const server = stubServer();
    renderDocuments('/documents/library');
    trash(await pick('fattura_2026_031.pdf', 'fattura_2026_044.pdf'));

    const toast = await screen.findByText('2 documenti spostati nel cestino.');
    expect(posted(server, '/trash')).toEqual([
      '/api/documents/d1/trash',
      '/api/documents/d2/trash',
    ]);
    expect(screen.queryByRole('toolbar', { name: 'Modifica in blocco' })).toBeNull();

    fireEvent.click(
      within(toast.closest('div') ?? document.body).getByRole('button', { name: 'Annulla' }),
    );
    expect(await screen.findByText('2 documenti ripristinati.')).toBeTruthy();
    expect(posted(server, '/restore')).toHaveLength(2);
  });

  it('takes the whole filter but the one unticked', async () => {
    const server = stubServer();
    server.library.page = { ...PAGE, total: PAGE.rows.length };
    renderDocuments('/documents/library');
    const bar = await pick('fattura_2026_031.pdf');
    fireEvent.click(within(bar).getByRole('button', { name: /seleziona tutti/i }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Seleziona fattura_2026_044.pdf' }));
    // The whole filter is counted again before anything can be done with it.
    await waitFor(() => {
      expect(within(bar).getByRole('button', { name: 'Elimina' })).toHaveProperty(
        'disabled',
        false,
      );
    });
    trash(bar);

    await waitFor(() => {
      expect(posted(server, '/trash')).toHaveLength(PAGE.rows.length - 1);
    });
    expect(posted(server, '/trash')).not.toContain('/api/documents/d2/trash');
  });

  it('moves nothing when the filter no longer holds what the title counts', async () => {
    const server = stubServer();
    server.library.page = { ...PAGE, total: PAGE.rows.length };
    renderDocuments('/documents/library');
    const bar = await pick('fattura_2026_031.pdf');
    fireEvent.click(within(bar).getByRole('button', { name: /seleziona tutti/i }));
    const button = () => within(bar).getByRole('button', { name: 'Elimina' });
    await waitFor(() => {
      expect(button()).toHaveProperty('disabled', false);
    });
    // A paper arrives after the count the person is looking at.
    const arrived = { ...PAGE.rows[0], id: 'd9', source_key: 'chat/d9.pdf', file_name: 'd9.pdf' };
    server.library.page = {
      ...PAGE,
      rows: [...PAGE.rows, arrived] as typeof PAGE.rows,
      total: PAGE.rows.length + 1,
    };
    fireEvent.click(button());

    expect(
      await screen.findByText(
        'I documenti del filtro sono cambiati: non ho spostato nulla. Controlla il numero e premi di nuovo Elimina.',
      ),
    ).toBeTruthy();
    expect(posted(server, '/trash')).toEqual([]);
    expect(await screen.findByText('3 selezionati')).toBeTruthy();
  });

  it('says how many did not go, and keeps the undo of those that did', async () => {
    stubServer();
    const original = fetch;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
        urlOf(input).endsWith('/d2/trash')
          ? Promise.resolve(new Response('{}', { status: 500 }))
          : original(input, init),
      ),
    );
    renderDocuments('/documents/library');
    trash(await pick('fattura_2026_031.pdf', 'fattura_2026_044.pdf'));

    expect(
      await screen.findByText('“d1.pdf” spostato nel cestino. Uno non è stato spostato: riprova.'),
    ).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Annulla' })).toBeTruthy();
  });
});
