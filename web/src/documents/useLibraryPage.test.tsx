import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { PAGE, renderDocuments, stubServer, urlOf } from './documentsTestServer';
import i18n from '@/i18n/i18n';

afterEach(() => {
  vi.unstubAllGlobals();
});

type Server = ReturnType<typeof stubServer>;

/** The counts each request of the library's page asked: the page asks facets or none, the other
 * counters total or only. */
function pageCounts(server: Server): (string | null)[] {
  return server.lists
    .map((params) => params.get('counts'))
    .filter((counts) => counts !== 'only' && counts !== 'total');
}

/** gate holds the list requests a test names until it opens them again, or answers them 503. */
function gate(holds: (params: URLSearchParams) => boolean) {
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

const asks = (counts: string) => (params: URLSearchParams) => params.get('counts') === counts;

describe('useLibraryPage', () => {
  it('counts a filter once, then reads rows alone to turn pages, sort and resize', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer();
    server.library.page = { ...PAGE, total: 120 };
    const rows = gate(asks('none'));
    renderDocuments('/documents/library?limit=25');
    expect(await screen.findByText('120 documenti')).toBeTruthy();
    expect(pageCounts(server)).toEqual(['facets']);

    rows.close();
    fireEvent.click(screen.getByRole('button', { name: 'Pagina successiva' }));
    await waitFor(() => {
      expect(pageCounts(server)).toEqual(['facets', 'none']);
    });
    expect(screen.getByText('120 documenti')).toBeTruthy();
    expect(screen.getByText('26–50 di 120')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Controparte' }));
    const menu = await screen.findByRole('dialog', { name: 'Controparte' });
    expect(within(menu).getByRole('checkbox', { name: /Gialli Import\s*9/ })).toBeTruthy();
    fireEvent.keyDown(menu, { key: 'Escape' });
    rows.open();
    expect(await screen.findByText('fattura_2026_044.pdf')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Pagina precedente' }));
    await screen.findByText('1–25 di 120');
    fireEvent.click(screen.getByRole('button', { name: 'Direzione ordinamento' }));
    await waitFor(() => {
      expect(pageCounts(server)).toHaveLength(4);
    });
    fireEvent.keyDown(screen.getByRole('combobox', { name: 'Per pagina' }), { key: 'ArrowDown' });
    fireEvent.click(await screen.findByRole('option', { name: '50' }));
    await waitFor(() => {
      expect(pageCounts(server)).toEqual(['facets', 'none', 'none', 'none', 'none']);
    });
    expect(await screen.findByText('1–50 di 120')).toBeTruthy();
  });

  it('counts another filter, and the first one again when it comes back', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer();
    renderDocuments();
    const suggestions = await screen.findByRole('button', { name: /Suggerimenti/ });
    await screen.findByText('24 documenti');
    fireEvent.click(suggestions);
    await waitFor(() => {
      expect(server.lists.at(-1)?.get('needs_review')).toBe('true');
    });
    fireEvent.click(suggestions);
    await waitFor(() => {
      expect(pageCounts(server)).toEqual(['facets', 'facets', 'facets']);
    });
    expect(server.lists.at(-1)?.get('needs_review')).toBeNull();
    expect(await screen.findByText('24 documenti')).toBeTruthy();
  });

  it('counts again after a write: an edit, a review, a label and an upload', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer();
    const { client } = renderDocuments();
    await screen.findByText('24 documenti');
    // What a saved edit and a review in the detail, a label saved in the lists, and an upload
    // that reached the library each invalidate.
    for (const queryKey of [
      ['documents', 'documents-test'],
      ['documents'],
      ['documents', 'documents-test'],
    ]) {
      const before = pageCounts(server).length;
      await act(() => client.invalidateQueries({ queryKey }));
      expect(pageCounts(server).slice(before)).toEqual(['facets']);
    }
    server.library.page = { ...PAGE, total: 25 };
    fireEvent.click(
      await screen.findByRole('checkbox', { name: 'Seleziona fattura_2026_031.pdf' }),
    );
    const bar = screen.getByRole('toolbar', { name: 'Modifica in blocco' });
    fireEvent.click(within(bar).getByRole('button', { name: 'Controparte' }));
    fireEvent.click(await screen.findByRole('button', { name: /Rossi SRL/ }));
    fireEvent.click(within(bar).getByRole('button', { name: 'Applica' }));
    const confirm = await screen.findByRole('dialog', { name: 'Confermi la modifica?' });
    const before = pageCounts(server).length;
    fireEvent.click(within(confirm).getByRole('button', { name: 'Conferma' }));
    expect(await screen.findByText('25 documenti')).toBeTruthy();
    expect(pageCounts(server).slice(before)).toEqual(['facets']);
  });

  it('counts again on coming back from a document, and never shows zero meanwhile', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer();
    const counts = gate(asks('facets'));
    const { router } = renderDocuments();
    await screen.findByText('24 documenti');
    await act(() => router.navigate('/documents/document/d2?from=%2Fdocuments%2Flibrary'));
    await screen.findByRole('heading', { name: 'fattura_2026_044.pdf' });
    counts.close();
    const before = server.lists.length;
    await act(() => router.navigate('/documents/library'));
    await waitFor(() => {
      expect(server.lists.slice(before).map((params) => params.get('counts'))).toEqual(['facets']);
    });
    expect(screen.queryByText('0 documenti')).toBeNull();
    expect(screen.getByRole('status').textContent).toBe("Caricamento dell'archivio...");
    counts.open();
    expect(await screen.findByText('24 documenti')).toBeTruthy();
  });

  it('shows a failed page, and counts again on Riprova', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer();
    server.library.page = { ...PAGE, total: 120 };
    const rows = gate(asks('none'));
    renderDocuments();
    await screen.findByText('120 documenti');
    rows.fail(true);
    fireEvent.click(screen.getByRole('button', { name: 'Pagina successiva' }));
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain("Impossibile caricare l'archivio.");
    rows.fail(false);
    fireEvent.click(within(alert).getByRole('button', { name: 'Riprova' }));
    await waitFor(() => {
      expect(pageCounts(server)).toEqual(['facets', 'none', 'facets']);
    });
    expect(await screen.findByText('fattura_2026_044.pdf')).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('asks only the total for a number, and the total with the overview’s recent rows', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer(7);
    const { router } = renderDocuments();
    expect(await screen.findByRole('button', { name: /Suggerimenti\s*7/ })).toBeTruthy();
    const suggestions = server.requests.find((params) => params.get('needs_review') === 'true');
    expect(suggestions?.get('counts')).toBe('only');

    await act(() => router.navigate('/documents'));
    expect(await screen.findByText('fattura_2026_031.pdf')).toBeTruthy();
    await waitFor(() => {
      expect(server.lists.find((params) => params.get('inbox') === 'true')?.get('counts')).toBe(
        'only',
      );
    });
    expect(server.lists.find((params) => params.get('limit') === '6')?.get('counts')).toBe('total');
    expect(screen.getAllByText('24')).toHaveLength(2);

    await act(() => router.navigate('/documents/lists'));
    fireEvent.mouseDown(await screen.findByRole('tab', { name: 'Campi personalizzati' }));
    fireEvent.click(screen.getByRole('tab', { name: 'Campi personalizzati' }));
    await waitFor(() => {
      expect(
        server.lists.filter((params) => params.has('custom')).map((p) => p.get('counts')),
      ).toEqual(['only', 'only']);
    });
  });

  it('works against a server that answers every count, whatever it was asked', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer();
    server.library.page = { ...PAGE, total: 120 };
    server.library.ignoreCounts = true;
    renderDocuments('/documents/library?limit=25');
    await screen.findByText('120 documenti');
    fireEvent.click(screen.getByRole('button', { name: 'Pagina successiva' }));
    expect(await screen.findByText('26–50 di 120')).toBeTruthy();
    expect(await screen.findByText('fattura_2026_044.pdf')).toBeTruthy();
    expect(pageCounts(server)).toEqual(['facets', 'none']);
  });

  it('shows an error, never a zero, when the counts it asked for are missing', async () => {
    await act(() => i18n.changeLanguage('it'));
    stubServer();
    const original = fetch;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(urlOf(input), 'http://cockpit.test');
        if (url.pathname === '/api/documents' && url.searchParams.get('counts') === 'facets')
          return Promise.resolve(Response.json({ rows: PAGE.rows }));
        return original(input, init);
      }),
    );
    renderDocuments();
    expect((await screen.findByRole('alert')).textContent).toContain(
      "Impossibile caricare l'archivio.",
    );
    expect(screen.queryByText('0 documenti')).toBeNull();
  });
});
