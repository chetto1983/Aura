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
  await screen.findAllByText('fattura_2026_031', { selector: '[data-title]' });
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
        'I documenti del filtro sono cambiati: non ho spostato nulla. Controlla il numero ed elimina di nuovo.',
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
      await screen.findByText(
        '«d1.pdf» spostato nel cestino. Uno non è stato spostato: è ancora nell’elenco.',
      ),
    ).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Annulla' })).toBeTruthy();
  });
});

const titles = () =>
  Array.from(document.querySelectorAll('[data-title]'), (node) => node.textContent);

/** lagging is a server that still lists what was moved, as it does until the ingest drops it. */
function lagging() {
  const server = stubServer();
  server.library.page = { ...PAGE, total: PAGE.rows.length };
  server.toCheck = { rows: PAGE.rows.slice(0, 1), total: 1 };
  server.taken = (key) => server.library.page.rows.find((row) => row.source_key === key);
  return server;
}

/** intercept answers the requests it is given in the server's place. */
function intercept(answer: (url: URL, method: string) => Promise<Response> | Response | undefined) {
  const original = fetch;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(urlOf(input), 'http://cockpit.test');
      const found = answer(url, init?.method ?? 'GET');
      return found === undefined ? original(input, init) : Promise.resolve(found);
    }),
  );
}

describe('a moved paper', () => {
  it('leaves the list and the counts while the server still lists it, until "Annulla"', async () => {
    lagging();
    const { client } = renderDocuments('/documents/library');
    const all = PAGE.rows.length;
    trash(await pick('fattura_2026_031.pdf'));

    await screen.findByText(/spostato nel cestino/);
    await act(() => client.invalidateQueries({ queryKey: ['documents'] }));
    await waitFor(() => {
      expect(screen.getByText(new RegExp(`^${String(all - 1)} document[io]$`))).toBeTruthy();
    });
    expect(titles()).not.toContain('fattura_2026_031');
    expect(titles()).toContain('fattura_2026_044');

    fireEvent.click(screen.getByRole('button', { name: 'Annulla' }));
    await waitFor(() => {
      expect(titles()).toContain('fattura_2026_031');
      expect(screen.getByText(`${String(all)} documenti`)).toBeTruthy();
    });
  });

  it('stays in the list when it could not be moved', async () => {
    lagging();
    intercept((url) =>
      url.pathname === '/api/documents/d2/trash' ? new Response('{}', { status: 500 }) : undefined,
    );
    renderDocuments('/documents/library');
    trash(await pick('fattura_2026_031.pdf', 'fattura_2026_044.pdf'));
    await screen.findByText(/Uno non è stato spostato: è ancora nell’elenco\./);
    await waitFor(() => {
      expect(titles()).not.toContain('fattura_2026_031');
    });
    expect(titles()).toContain('fattura_2026_044');
  });
});

describe('a page emptied by the move', () => {
  it('says the papers were moved while the rest has not come up', async () => {
    const server = lagging();
    server.toCheck = { rows: [], total: 0 };
    server.library.page = { ...PAGE, total: PAGE.rows.length + 20 };
    renderDocuments('/documents/library');
    await startSelecting();
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Seleziona questa pagina' }));
    trash(screen.getByRole('toolbar', { name: 'Modifica in blocco' }));
    expect(await screen.findByText(/Sto aggiornando l’elenco/)).toBeTruthy();
    expect(screen.queryByText('Nessun documento corrisponde a questa vista.')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Azzera filtri' })).toBeNull();
  });

  it('goes back to the last page that has papers', async () => {
    const server = stubServer();
    server.library.page = { ...PAGE, rows: [], total: 50 };
    const { router } = renderDocuments('/documents/library?offset=50');
    await waitFor(() => {
      expect(router.state.location.search).toContain('offset=0');
    });
  });
});

describe('a whole filter that holds more than the page', () => {
  const extra = { ...PAGE.rows[0], id: 'd9', source_key: 'chat/d9.pdf', file_name: 'd9.pdf' };
  const count = PAGE.rows.length + 1;

  async function ask(hold?: Promise<void>) {
    const server = stubServer();
    server.library.page = { ...PAGE, total: count };
    intercept((url, method) => {
      if (method === 'GET' && url.searchParams.get('limit') === '100') {
        const first = url.searchParams.get('offset') === '0';
        return Response.json({ rows: first ? [...PAGE.rows, extra] : [], total: count });
      }
      if (hold && url.pathname === '/api/documents/d2/trash') {
        server.writes.push({ method, path: url.pathname, body: undefined });
        const moved = { record_id: 'r-d2', file_name: 'd2.pdf', original_key: 'chat/d2.pdf' };
        return hold.then(() => Response.json({ trashed: moved }));
      }
      return undefined;
    });
    const { router } = renderDocuments('/documents/library');
    const bar = await pick('fattura_2026_031.pdf');
    fireEvent.click(within(bar).getByRole('button', { name: /seleziona tutti/i }));
    await waitFor(() => {
      expect(within(bar).getByRole('button', { name: 'Elimina' })).toHaveProperty(
        'disabled',
        false,
      );
    });
    trash(bar);
    const dialog = await screen.findByRole('dialog', {
      name: `Sposto ${String(count)} documenti nel Cestino?`,
    });
    return { server, router, bar, dialog };
  }

  it('asks also when the number fits the page but not every paper is on it', async () => {
    const server = stubServer();
    server.library.page = { ...PAGE, total: count };
    intercept((url, method) =>
      method === 'GET' && url.searchParams.get('limit') === '100'
        ? Response.json({
            rows: url.searchParams.get('offset') === '0' ? [...PAGE.rows, extra] : [],
            total: count,
          })
        : undefined,
    );
    renderDocuments('/documents/library');
    const bar = await pick('fattura_2026_031.pdf');
    fireEvent.click(within(bar).getByRole('button', { name: /seleziona tutti/i }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Seleziona fattura_2026_044.pdf' }));
    await waitFor(() => {
      expect(within(bar).getByRole('button', { name: 'Elimina' })).toHaveProperty(
        'disabled',
        false,
      );
    });
    trash(bar);
    await screen.findByRole('dialog', { name: /nel Cestino\?$/ });
    expect(posted(server, '/trash')).toEqual([]);
  });

  it('drops the question when the list becomes another', async () => {
    const { server, router } = await ask();
    await act(() => router.navigate('/documents/library?q=altro'));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(posted(server, '/trash')).toEqual([]);
  });

  it('asks once, and moves exactly those after one yes, however often pressed', async () => {
    const { server, dialog } = await ask();
    expect(posted(server, '/trash')).toEqual([]);
    const yes = within(dialog).getByRole('button', { name: 'Sposta nel Cestino' });
    fireEvent.click(yes);
    fireEvent.click(yes);
    await screen.findByText(`${String(count)} documenti spostati nel cestino.`);
    expect(posted(server, '/trash')).toHaveLength(count);
  });

  it('moves nothing when the answer is no', async () => {
    const { server, dialog } = await ask();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Annulla' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(posted(server, '/trash')).toEqual([]);
  });

  it('stops at the cross, and says what had gone, with its undo', async () => {
    let release: () => void = () => undefined;
    const hold = new Promise<void>((resolve) => {
      release = resolve;
    });
    const { server, bar, dialog } = await ask(hold);
    fireEvent.click(within(dialog).getByRole('button', { name: 'Sposta nel Cestino' }));
    await waitFor(() => {
      expect(posted(server, '/trash')).toHaveLength(2);
    });
    fireEvent.click(within(bar).getByRole('button', { name: 'Annulla selezione' }));
    await act(async () => {
      release();
      await hold;
    });
    await screen.findByText(
      '2 documenti spostati nel cestino. Mi sono fermata: gli altri sono rimasti dov’erano.',
    );
    expect(posted(server, '/trash')).toHaveLength(2);
    expect(screen.getByRole('button', { name: 'Annulla' })).toBeTruthy();
  });
});
