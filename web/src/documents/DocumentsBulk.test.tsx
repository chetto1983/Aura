import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  gate,
  labelReads,
  PAGE,
  renderDocuments,
  startSelecting,
  stubServer,
  urlOf,
} from './documentsTestServer';
import { EMPTY_FILTER } from './documentsApi';
import { useBulkEdit } from './useBulkEdit';
import { BulkBar } from './BulkBar';
import { NO_PENDING } from './bulkModel';
import i18n from '@/i18n/i18n';

afterEach(() => {
  vi.unstubAllGlobals();
});

async function selectBoth() {
  await screen.findByText('fattura_2026_031', { selector: '[data-title]' });
  await startSelecting();
  fireEvent.click(await screen.findByRole('checkbox', { name: 'Seleziona fattura_2026_031.pdf' }));
  fireEvent.click(screen.getByRole('checkbox', { name: 'Seleziona fattura_2026_044.pdf' }));
  return screen.getByRole('toolbar', { name: 'Modifica in blocco' });
}

/** clearType asks "no type" on the selection and confirms it. */
async function clearType(bar: HTMLElement) {
  fireEvent.click(within(bar).getByRole('button', { name: 'Tipo' }));
  fireEvent.click(await screen.findByRole('button', { name: /Nessun tipo/ }));
  await waitFor(() => {
    expect(within(bar).getByRole('button', { name: 'Applica' }).hasAttribute('disabled')).toBe(
      false,
    );
  });
  fireEvent.click(within(bar).getByRole('button', { name: 'Applica' }));
  const confirm = await screen.findByRole('dialog', { name: 'Confermi la modifica?' });
  fireEvent.click(within(confirm).getByRole('button', { name: 'Conferma' }));
}

const facetRequests = (lists: readonly URLSearchParams[]) =>
  lists.filter((params) => params.get('counts') === 'facets').length;

interface Removed {
  diff: { remove: { field: string; value_key: string }[] };
}
const removedTypes = (post: unknown) => (post as Removed).diff.remove.map((v) => v.value_key);

/** failCounts makes every facets request answer 503 while it is on. */
function failCounts() {
  const original = fetch;
  const state = { on: false };
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(urlOf(input), 'http://cockpit.test');
      if (
        state.on &&
        url.pathname === '/api/documents' &&
        url.searchParams.get('counts') === 'facets'
      )
        return Promise.resolve(new Response('{}', { status: 503 }));
      return original(input, init);
    }),
  );
  return state;
}

describe('a long counterparty name in the bulk bar menu', () => {
  it('keeps its full text, carries it as a title and wraps on two lines instead of truncating', async () => {
    await act(() => i18n.changeLanguage('it'));
    const long =
      'Studio Commercialista Rossi Bianchi e Associati Società tra Professionisti S.r.l.';
    const empty = { type: [], counterparty: [], tags: [] };
    render(
      <BulkBar
        customFields={[]}
        canClearCustom={false}
        count={2}
        filterTotal={null}
        onSelectFilter={vi.fn()}
        onClear={vi.fn()}
        canTrash={false}
        onTrash={vi.fn()}
        lists={{
          ...empty,
          counterparty: [
            {
              id: 'c-long',
              kind: 'counterparty',
              name: long,
              match_algorithm: 'none',
              match_pattern: '',
              case_insensitive: true,
            },
          ],
        }}
        stateOf={() => ({ state: 'none', count: 0 })}
        pending={NO_PENDING}
        onPendingChange={vi.fn()}
        canApply={false}
        onApply={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Corrispondente' }));
    const menu = await screen.findByRole('dialog', { name: 'Corrispondente, sui 2 selezionati' });
    const name = within(menu).getByText(long);
    expect(name.getAttribute('title')).toBe(long);
    expect(name.className).toContain('line-clamp-2');
    expect(name.className).toContain('leading-tight');
    expect(name.className).not.toContain('truncate');
    expect(menu.className).toContain('w-96');
  });
});

describe('bulk edit', () => {
  it('says so when the only picked document is gone, and that nothing changed', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer([{ status: 404, body: { error: 'not_found' } }]);
    renderDocuments();
    await screen.findByText('fattura_2026_031', { selector: '[data-title]' });
    await startSelecting();
    // The stub has no detail for d1: it is the one that is gone.
    fireEvent.click(screen.getByRole('checkbox', { name: 'Seleziona fattura_2026_031.pdf' }));
    await clearType(screen.getByRole('toolbar', { name: 'Modifica in blocco' }));
    const dialog = await screen.findByRole('dialog', { name: 'Confermi la modifica?' });
    await waitFor(() => {
      expect(dialog.textContent).toContain(
        'Il documento scelto non c’è più: non è stato cambiato nulla.',
      );
    });
    expect(dialog.textContent).not.toMatch(/conferma di nuovo|su 0 documenti|Togli tipo/);
    expect(within(dialog).getByRole('button', { name: 'Conferma' })).toHaveProperty(
      'disabled',
      true,
    );
    expect(screen.getByRole('heading', { name: '0 selezionati', hidden: true })).toBeTruthy();
    expect(server.posts).toHaveLength(1);
  });

  it.each(['Annulla', 'Escape'])(
    'lets a %s during the re-read win: nothing comes back',
    async (how) => {
      await act(() => i18n.changeLanguage('it'));
      const server = stubServer([{ status: 404, body: { error: 'not_found' } }]);
      let release: () => void = () => undefined;
      const held = new Promise<void>((resolve) => {
        release = resolve;
      });
      let reads = 0;
      const original = fetch;
      vi.stubGlobal(
        'fetch',
        vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
          if (/\/api\/documents\/d\d$/.test(urlOf(input))) {
            reads++;
            await held;
          }
          return original(input, init);
        }),
      );
      renderDocuments();
      await selectBoth();
      await clearType(screen.getByRole('toolbar', { name: 'Modifica in blocco' }));
      await waitFor(() => {
        expect(reads).toBe(2);
      });
      const dialog = screen.getByRole('dialog', { name: 'Confermi la modifica?' });
      if (how === 'Annulla')
        fireEvent.click(within(dialog).getByRole('button', { name: 'Annulla' }));
      else fireEvent.keyDown(dialog, { key: 'Escape' });
      await act(async () => {
        release();
        await new Promise((resolve) => setTimeout(resolve, 20));
      });
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(screen.getByRole('heading', { name: '2 selezionati' })).toBeTruthy();
      expect(server.posts).toHaveLength(1);
    },
  );

  it('reads the picked documents a few at a time', async () => {
    const first = PAGE.rows[0];
    if (!first) throw new Error('Missing document fixture');
    const many = Array.from({ length: 20 }, (_, i) => ({ ...first, id: `m${String(i)}` }));
    let running = 0;
    let most = 0;
    let reads = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        if (urlOf(input).endsWith('/bulk'))
          return new Response('{"error":"not_found"}', { status: 404 });
        // Only a document's own read counts: the page also asks who is signed in.
        if (!/\/api\/documents\/m\d+$/.test(urlOf(input))) return new Response('{}');
        reads++;
        most = Math.max(most, ++running);
        await new Promise((resolve) => setTimeout(resolve, 1));
        running--;
        return new Response('{}', { status: 404 });
      }),
    );
    const { result } = renderHook(
      () =>
        useBulkEdit({
          rows: many,
          onTrashed: vi.fn(),
          total: 24,
          filter: EMPTY_FILTER,
          facets: PAGE.facets,
          recount: () => Promise.resolve(),
        }),
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>
        ),
      },
    );
    act(() => {
      result.current.startSelecting();
    });
    act(() => {
      result.current.selectionApi.togglePage();
    });
    act(() => {
      result.current.bar.onPendingChange({ ...NO_PENDING, type: null });
    });
    act(() => {
      result.current.confirm.onConfirm();
    });
    await waitFor(() => {
      expect(result.current.confirm.gone).toBe(20);
    });
    expect(reads).toBe(20);
    expect(most).toBeLessThanOrEqual(6);
  });

  it('drops a picked document that is gone, and asks again about what is left', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer([
      { status: 404, body: { error: 'not_found', message: '1 of 2 documents' } },
      { status: 200, body: { applied: 1 } },
    ]);
    renderDocuments();
    await selectBoth();
    // The stub holds d2's detail and none for d1: d1 is the one that is gone.
    await clearType(screen.getByRole('toolbar', { name: 'Modifica in blocco' }));
    const confirm = await screen.findByRole('dialog', { name: 'Confermi la modifica?' });
    await waitFor(() => {
      expect(confirm.textContent).toContain('Un documento scelto non c’è più');
    });
    expect(confirm.textContent).toContain('su 1 documento');
    expect(confirm.textContent).not.toContain('1 of 2');
    fireEvent.click(within(confirm).getByRole('button', { name: 'Conferma' }));
    await waitFor(() => {
      expect(server.posts).toHaveLength(2);
    });
    expect((server.posts[1] as { selection: { ids: string[] } }).selection.ids).toEqual(['d2']);
  });

  it('shows each value on all, some or none of the selected documents', async () => {
    await act(() => i18n.changeLanguage('it'));
    stubServer();
    renderDocuments();
    const bar = await selectBoth();
    expect(within(bar).getByText('2 selezionati')).toBeTruthy();
    fireEvent.click(within(bar).getByRole('button', { name: 'Corrispondente' }));
    const menu = await screen.findByRole('dialog', { name: 'Corrispondente, sui 2 selezionati' });
    expect(within(menu).getByRole('button', { name: /Gialli Import.*su 1 di 2/ })).toBeTruthy();
    expect(within(menu).getByRole('button', { name: /Rossi SRL.*su nessuno/ })).toBeTruthy();
    fireEvent.click(within(bar).getByRole('button', { name: 'Tipo' }));
    const types = await screen.findByRole('dialog', { name: 'Tipo, sui 2 selezionati' });
    expect(within(types).getByRole('button', { name: /Fattura.*su tutti/ })).toBeTruthy();
  });

  it('applies only the difference, after a confirmation naming it and the count', async () => {
    await act(() => i18n.changeLanguage('it'));
    const { posts } = stubServer();
    renderDocuments();
    const bar = await selectBoth();
    fireEvent.click(within(bar).getByRole('button', { name: 'Corrispondente' }));
    const menu = await screen.findByRole('dialog', { name: 'Corrispondente, sui 2 selezionati' });
    fireEvent.click(within(menu).getByRole('button', { name: /Gialli Import/ }));
    expect(within(menu).getByRole('button', { name: /Gialli Import.*→ tutti/ })).toBeTruthy();
    fireEvent.click(within(bar).getByRole('button', { name: 'Applica' }));
    const confirm = await screen.findByRole('dialog', { name: 'Confermi la modifica?' });
    expect(confirm.textContent).toContain('Gialli Import');
    expect(confirm.textContent).toContain('2 documenti');
    const reads = labelReads();
    fireEvent.click(within(confirm).getByRole('button', { name: 'Conferma' }));
    await waitFor(() => {
      expect(posts).toHaveLength(1);
    });
    await waitFor(() => {
      expect(labelReads()).toBe(reads + 3);
    });
    expect(posts[0]).toEqual({
      selection: { ids: ['d1', 'd2'] },
      diff: { set: [{ field: 'counterparty', value_key: 'c-gialli' }], remove: [] },
    });
    await waitFor(() => {
      expect(screen.queryByRole('toolbar', { name: 'Modifica in blocco' })).toBeNull();
    });
  });

  it('applies to every document of the filter, and asks again when the count changed', async () => {
    await act(() => i18n.changeLanguage('it'));
    const { posts } = stubServer([
      { status: 409, body: { error: 'count_changed', count: 25 } },
      { status: 200, body: { applied: 25 } },
    ]);
    renderDocuments();
    const bar = await selectBoth();
    fireEvent.click(within(bar).getByRole('button', { name: 'seleziona tutti i 24 del filtro' }));
    expect(within(bar).getByText('24 selezionati')).toBeTruthy();
    fireEvent.click(within(bar).getByRole('button', { name: 'Etichette' }));
    const menu = await screen.findByRole('dialog', { name: 'Etichette, sui 24 selezionati' });
    fireEvent.click(within(menu).getByRole('button', { name: /ricambi/ }));
    fireEvent.click(within(bar).getByRole('button', { name: 'Applica' }));
    let confirm = await screen.findByRole('dialog', { name: 'Confermi la modifica?' });
    expect(confirm.textContent).toContain('24 documenti');
    fireEvent.click(within(confirm).getByRole('button', { name: 'Conferma' }));
    await waitFor(() => {
      expect(screen.getByRole('dialog', { name: 'Confermi la modifica?' }).textContent).toContain(
        '25 documenti',
      );
    });
    confirm = screen.getByRole('dialog', { name: 'Confermi la modifica?' });
    expect(confirm.textContent).toContain('Il filtro ora contiene 25 documenti');
    fireEvent.click(within(confirm).getByRole('button', { name: 'Conferma' }));
    await waitFor(() => {
      expect(posts).toHaveLength(2);
    });
    interface Sent {
      selection: { expected_count: number; exclude: string[] };
    }
    const [first, second] = posts as [Sent, Sent];
    expect(first.selection.expected_count).toBe(24);
    expect(first.selection.exclude).toEqual([]);
    expect(second.selection.expected_count).toBe(25);
  });

  it('counts the whole filter again when it is selected after turning pages', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer();
    server.library.page = { ...PAGE, total: 120 };
    renderDocuments();
    await screen.findByText('120 documenti');
    fireEvent.click(screen.getByRole('button', { name: 'Pagina successiva' }));
    await screen.findByText('51–100 di 120');
    server.library.page = {
      ...PAGE,
      total: 120,
      facets: { ...PAGE.facets, type: { 't-fattura': 20, 't-nuovo': 3 } },
    };
    const bar = await selectBoth();
    const counted = facetRequests(server.lists);
    fireEvent.click(within(bar).getByRole('button', { name: 'seleziona tutti i 120 del filtro' }));
    await waitFor(() => {
      expect(facetRequests(server.lists)).toBe(counted + 1);
    });
    await clearType(bar);
    await waitFor(() => {
      expect(server.posts).toHaveLength(1);
    });
    expect(removedTypes(server.posts[0])).toEqual(['t-fattura', 't-nuovo']);
  });

  it('counts again on a changed count, and removes what the second count names', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer([
      { status: 409, body: { error: 'count_changed', count: 25 } },
      { status: 200, body: { applied: 25 } },
    ]);
    renderDocuments();
    const bar = await selectBoth();
    fireEvent.click(within(bar).getByRole('button', { name: 'seleziona tutti i 24 del filtro' }));
    await waitFor(() => {
      expect(facetRequests(server.lists)).toBe(2);
    });
    server.library.page = {
      ...PAGE,
      total: 25,
      facets: { ...PAGE.facets, type: { 't-fattura': 20, 't-altro': 1 } },
    };
    await clearType(bar);
    await waitFor(() => {
      expect(screen.getByRole('dialog', { name: 'Confermi la modifica?' }).textContent).toContain(
        'Il filtro ora contiene 25 documenti',
      );
    });
    expect(facetRequests(server.lists)).toBe(3);
    const confirm = screen.getByRole('dialog', { name: 'Confermi la modifica?' });
    fireEvent.click(within(confirm).getByRole('button', { name: 'Conferma' }));
    await waitFor(() => {
      expect(server.posts).toHaveLength(2);
    });
    expect(removedTypes(server.posts[0])).toEqual(['t-fattura']);
    expect(removedTypes(server.posts[1])).toEqual(['t-altro', 't-fattura']);
  });

  it('keeps the ticked documents when the whole filter cannot be counted again', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer();
    const counts = failCounts();
    renderDocuments();
    const bar = await selectBoth();
    counts.on = true;
    fireEvent.click(within(bar).getByRole('button', { name: 'seleziona tutti i 24 del filtro' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
    await waitFor(() => {
      expect(within(bar).getByText('2 selezionati')).toBeTruthy();
    });
    expect(
      within(bar).getByRole('button', { name: 'seleziona tutti i 24 del filtro' }),
    ).toBeTruthy();
    expect(server.posts).toHaveLength(0);
  });

  it('says so, and sends nothing more, when a changed count cannot be counted again', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer([{ status: 409, body: { error: 'count_changed', count: 25 } }]);
    const counts = failCounts();
    renderDocuments();
    const bar = await selectBoth();
    fireEvent.click(within(bar).getByRole('button', { name: 'seleziona tutti i 24 del filtro' }));
    await waitFor(() => {
      expect(facetRequests(server.lists)).toBe(2);
    });
    counts.on = true;
    await clearType(bar);
    const failed = await within(
      screen.getByRole('dialog', { name: 'Confermi la modifica?' }),
    ).findByRole('alert');
    expect(failed.textContent).toBe(
      "La modifica non è andata a buon fine. Impossibile caricare l'archivio.",
    );
    expect(server.posts).toHaveLength(1);
  });

  it('keeps the whole filter selected when the page is turned while it is counted', async () => {
    await act(() => i18n.changeLanguage('it'));
    const server = stubServer();
    server.library.page = { ...PAGE, total: 120 };
    const counts = gate((params) => params.get('counts') === 'facets');
    renderDocuments();
    await screen.findByText('120 documenti');
    const bar = await selectBoth();
    counts.close();
    fireEvent.click(within(bar).getByRole('button', { name: 'seleziona tutti i 120 del filtro' }));
    await waitFor(() => {
      expect(facetRequests(server.lists)).toBe(2);
    });
    fireEvent.click(screen.getByRole('button', { name: 'Pagina successiva' }));
    await waitFor(() => {
      expect(facetRequests(server.lists)).toBe(3);
    });
    counts.open();
    await screen.findByText('51–100 di 120');
    await waitFor(() => {
      expect(within(bar).getByRole('button', { name: 'Applica' })).toBeTruthy();
    });
    expect(within(bar).getByText('120 selezionati')).toBeTruthy();
  });

  it('keeps a second select-all when the first count fails after a clear', async () => {
    stubServer();
    const recounts: { resolve: () => void; reject: () => void }[] = [];
    const recount = () =>
      new Promise<void>((resolve, reject) => {
        recounts.push({
          resolve,
          reject: () => {
            reject(new Error('not counted'));
          },
        });
      });
    const { result } = renderHook(
      () =>
        useBulkEdit({
          rows: PAGE.rows,
          onTrashed: vi.fn(),
          total: 24,
          filter: EMPTY_FILTER,
          facets: PAGE.facets,
          recount,
        }),
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>
        ),
      },
    );
    const tickTwo = () => {
      act(() => {
        PAGE.rows.forEach((row) => {
          result.current.selectionApi.toggle(row);
        });
      });
    };
    tickTwo();
    act(() => {
      result.current.bar.onSelectFilter();
    });
    act(() => {
      result.current.stopSelecting();
    });
    tickTwo();
    act(() => {
      result.current.bar.onSelectFilter();
    });
    await act(async () => {
      recounts[1]?.resolve();
      await Promise.resolve();
    });
    await act(async () => {
      recounts[0]?.reject();
      await Promise.resolve();
    });
    expect(result.current.bar.count).toBe(24);
  });
});
