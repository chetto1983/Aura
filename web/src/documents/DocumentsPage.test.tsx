import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DocumentRow } from './documentsApi';
import { gate, PAGE, renderDocuments, stubServer } from './documentsTestServer';
import type { SavedView } from './workspaceApi';
import i18n from '@/i18n/i18n';
import { PHONE_QUERY } from '@/shell/breakpoints';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});
afterEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  vi.unstubAllGlobals();
});

const view = (id: string, name: string, query: string): SavedView => ({
  id,
  name,
  version: 1,
  query,
  display: 'cards',
  pinned: false,
  dashboard: false,
});

function paper(id: string, name: string, extra: Partial<DocumentRow> = {}): DocumentRow {
  return {
    id,
    source_key: `chat/${name}`,
    file_name: name,
    size_bytes: 1,
    indexed_at: '2026-12-30 10:00:00.000',
    values: [],
    needs_review: false,
    ...extra,
  };
}

const WAITING = {
  rows: [paper('w1', 'offerta_estate.pdf'), paper('w2', 'casoni_istat.pdf')],
  total: 4,
};

const strip = () => screen.queryByRole('region', { name: 'Da controllare' });
const nav = () => screen.getByRole('navigation', { name: 'Sezioni' });

/** listed waits for the list itself, so that what is absent is absent for good. */
async function listed() {
  await screen.findByText('fattura_2026_031', { selector: '[data-title]' });
}

const askedInbox = (server: ReturnType<typeof stubServer>) =>
  waitFor(() => {
    expect(server.asides.some((params) => params.get('inbox') === 'true')).toBe(true);
  });

describe('the papers to check over the list', () => {
  it('stands over "Tutti" with its number and the way to them', async () => {
    const server = stubServer();
    server.toCheck = WAITING;
    renderDocuments('/documents');
    const region = await screen.findByRole('region', { name: 'Da controllare' });
    expect(within(region).getByText('4')).toBeTruthy();
    expect(within(region).getByText('offerta_estate')).toBeTruthy();
    expect(within(region).queryByRole('checkbox')).toBeNull();
    expect(within(region).getByRole('link', { name: 'Controllali' }).getAttribute('href')).toBe(
      '/documents/inbox',
    );
    await listed();
    const all = screen.getByRole('heading', { name: 'Tutti' });
    expect(region.compareDocumentPosition(all) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it.each(['/documents?type=t-fattura', '/documents?q=zefiro', '/documents/inbox'])(
    'is not there on %s',
    async (path) => {
      const server = stubServer();
      server.toCheck = WAITING;
      renderDocuments(path);
      await listed();
      expect(strip()).toBeNull();
    },
  );

  it('is not there when nothing waits', async () => {
    const server = stubServer();
    renderDocuments('/documents');
    await listed();
    await askedInbox(server);
    expect(strip()).toBeNull();
  });

  it('gives place to the selection', async () => {
    const server = stubServer();
    server.toCheck = WAITING;
    renderDocuments('/documents');
    await screen.findByRole('region', { name: 'Da controllare' });
    await listed();
    fireEvent.keyDown(screen.getByRole('button', { name: 'Altre opzioni' }), { key: 'Enter' });
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Seleziona' }));
    expect(strip()).toBeNull();
  });

  it('does not move the list under a person reading further down, and shows on the way back', async () => {
    const server = stubServer();
    const { client } = renderDocuments('/documents');
    await listed();
    await askedInbox(server);
    const scroller = document.querySelector<HTMLElement>('[data-page-scroll]');
    if (!scroller) throw new Error('the page has no scroller');
    scroller.scrollTop = 300;
    server.toCheck = WAITING;
    await act(() => client.invalidateQueries({ queryKey: ['documents'] }));
    // The column says it at once.
    await waitFor(() => {
      expect(within(nav()).getByRole('link', { name: /Da controllare\s*4/ })).toBeTruthy();
    });
    expect(strip()).toBeNull();
    scroller.scrollTop = 0;
    fireEvent.scroll(scroller);
    expect(await screen.findByRole('region', { name: 'Da controllare' })).toBeTruthy();
  });

  it('keeps its papers in place while one of them has the focus', async () => {
    const server = stubServer();
    server.toCheck = WAITING;
    const { client } = renderDocuments('/documents');
    const region = await screen.findByRole('region', { name: 'Da controllare' });
    await listed();
    const first = within(region).getByRole('button', { name: /offerta_estate/ });
    act(() => {
      first.focus();
    });
    server.toCheck = { rows: [paper('w0', 'nuova.pdf'), ...WAITING.rows], total: 5 };
    await act(() => client.invalidateQueries({ queryKey: ['documents'] }));
    await waitFor(() => {
      expect(within(nav()).getByRole('link', { name: /Da controllare\s*5/ })).toBeTruthy();
    });
    expect(within(region).queryByText('nuova')).toBeNull();
    act(() => {
      first.blur();
    });
    expect(await within(region).findByText('nuova')).toBeTruthy();
  });
});

describe('the side column', () => {
  it('lists Tutti, Da controllare and every saved view with its number, then the rest', async () => {
    const server = stubServer();
    server.toCheck = WAITING;
    server.views = [view('v1', 'Fatture 2026', 'type=t-fattura')];
    renderDocuments('/documents');
    await waitFor(() => {
      expect(
        within(nav())
          .getAllByRole('link')
          .map((link) => link.textContent),
      ).toEqual([
        'Tutti24',
        'Da controllare4',
        'Fatture 202624',
        'Etichette e tipi',
        'File',
        'Cestino',
      ]);
    });
    expect(within(nav()).getByText('Viste salvate')).toBeTruthy();
    expect(within(nav()).getByRole('link', { name: /Tutti/ }).getAttribute('aria-current')).toBe(
      'page',
    );
  });

  it('shows a view by its name alone when its number cannot be had', async () => {
    const server = stubServer();
    server.views = [view('v1', 'Furgone', 'q=furgone')];
    const original = fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) =>
      typeof input === 'string' && input.includes('q=furgone') && input.includes('counts=only')
        ? Promise.resolve(new Response('{}', { status: 503 }))
        : original(input, init),
    );
    renderDocuments('/documents');
    await listed();
    expect(await within(nav()).findByRole('link', { name: 'Furgone' })).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('renames a view, keeping the rest of it', async () => {
    const server = stubServer();
    server.views = [view('v1', 'Furgone', 'q=furgone')];
    renderDocuments('/documents');
    fireEvent.keyDown(await screen.findByRole('button', { name: 'Altre opzioni: Furgone' }), {
      key: 'Enter',
    });
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Rinomina' }));
    const dialog = await screen.findByRole('dialog');
    const name = within(dialog).getByRole('textbox', { name: 'Nome vista' });
    expect(name.getAttribute('value')).toBe('Furgone');
    fireEvent.change(name, { target: { value: '  Furgoni ' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(server.writes).toEqual([
      { method: 'PUT', path: '/api/documents/views/v1', body: view('v1', 'Furgoni', 'q=furgone') },
    ]);
  });
});

describe('the addresses of the pages that went', () => {
  it.each(['overview', 'processing', 'views', 'all'])(
    'leads /documents/%s to the page with its query',
    async (word) => {
      stubServer();
      const { router } = renderDocuments(`/documents/${word}?q=fattura`);
      await listed();
      expect(router.state.location.pathname).toBe('/documents');
      expect(router.state.location.search).toBe('?q=fattura');
      expect(router.state.historyAction).toBe('REPLACE');
    },
  );
});

describe('a library with no document', () => {
  it('says so in one sentence with Carica, with no number at zero', async () => {
    const server = stubServer();
    server.library.page = { rows: [], total: 0, facets: {} };
    renderDocuments('/documents');
    expect(await screen.findByText('Qui non c’è ancora nessun documento.')).toBeTruthy();
    expect(screen.getAllByRole('button', { name: 'Carica' })).toHaveLength(1);
    expect(strip()).toBeNull();
    expect(screen.queryByText('0 documenti')).toBeNull();
    expect(within(nav()).getByRole('link', { name: 'Tutti' }).textContent).toBe('Tutti');
  });
});

describe('nothing left to check', () => {
  const EMPTY = { ...PAGE, rows: [], total: 0 };

  it.each([
    ['it', 'Hai controllato tutto.', 'Tutti'],
    ['en', 'All checked.', 'All'],
  ])('says so in %s, with the way to every document alone', async (language, says, all) => {
    await act(() => i18n.changeLanguage(language));
    const server = stubServer();
    server.library.page = EMPTY;
    const { router } = renderDocuments('/documents/inbox');
    const said = await screen.findByRole('heading', { name: says }, { timeout: 10_000 });
    expect(screen.queryByRole('button', { name: /Azzera filtri|Clear filters/ })).toBeNull();
    const box = said.parentElement;
    if (!box) throw new Error('the sentence stands nowhere');
    expect(
      within(box)
        .getAllByRole('button')
        .map((item) => item.textContent),
    ).toEqual([all]);
    fireEvent.click(within(box).getByRole('button', { name: all }));
    expect(router.state.location.pathname).toBe('/documents/library');
  });

  it.each(['?type=t-fattura', '?q=zefiro', '?file_type=audio'])(
    'does not say so under a filter of the person’s: %s',
    async (search) => {
      const server = stubServer();
      server.library.page = EMPTY;
      renderDocuments(`/documents/inbox${search}`);
      expect(
        await screen.findByRole('button', { name: 'Azzera filtri' }, { timeout: 10_000 }),
      ).toBeTruthy();
      expect(screen.queryByText('Hai controllato tutto.')).toBeNull();
    },
  );
});

describe('back from a paper', () => {
  it.each(['/documents', '/documents/inbox', '/documents?type=t-fattura'])(
    'finds %s where it was left',
    async (path) => {
      const server = stubServer();
      server.toCheck = WAITING;
      const { router } = renderDocuments(path);
      await listed();
      const scroller = () => document.querySelector<HTMLElement>('[data-page-scroll]');
      const before = router.state.location.search;
      const list = scroller();
      if (!list) throw new Error('the page has no scroller');
      list.scrollTop = 240;
      fireEvent.click(screen.getByRole('button', { name: /fattura_2026_031/ }));
      expect(router.state.location.pathname).toBe('/documents/document/d1');
      await act(() => router.navigate(-1));
      await listed();
      expect(router.state.location.search).toBe(before);
      await waitFor(() => {
        expect(scroller()?.scrollTop).toBe(240);
      });
    },
  );
});

const scroller = () => {
  const found = document.querySelector<HTMLElement>('[data-page-scroll]');
  if (!found) throw new Error('the page has no scroller');
  return found;
};

describe('the strip and what the person was reading', () => {
  it('holds even its first papers from a person who scrolled while they loaded', async () => {
    const server = stubServer();
    server.toCheck = WAITING;
    const held = gate((params) => params.get('inbox') === 'true');
    held.close();
    renderDocuments('/documents');
    await listed();
    scroller().scrollTop = 300;
    held.open();
    await waitFor(() => {
      expect(within(nav()).getByRole('link', { name: /Da controllare\s*4/ })).toBeTruthy();
    });
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    expect(strip()).toBeNull();
    scroller().scrollTop = 0;
    fireEvent.scroll(scroller());
    expect(await screen.findByRole('region', { name: 'Da controllare' })).toBeTruthy();
  });

  it('shows its first papers although the mouse rests on the page', async () => {
    const matches = Reflect.get(Element.prototype, 'matches') as (s: string) => boolean;
    vi.spyOn(Element.prototype, 'matches').mockImplementation(function (this: Element, s: string) {
      return s === ':hover' || matches.call(this, s);
    });
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: query === '(hover: hover)',
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
    stubServer().toCheck = WAITING;
    renderDocuments('/documents');
    expect(await screen.findByRole('region', { name: 'Da controllare' })).toBeTruthy();
    vi.restoreAllMocks();
  });

  it('does not come back on a phone with the paper just confirmed', async () => {
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: query === PHONE_QUERY || query === '(max-width: 63.999rem)',
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
    const server = stubServer();
    server.toCheck = WAITING;
    const { router, client } = renderDocuments('/documents');
    await screen.findByRole('region', { name: 'Da controllare' });
    await listed();
    scroller().scrollTop = 240;
    fireEvent.click(screen.getByRole('button', { name: /fattura_2026_031/ }));
    server.toCheck = { rows: [paper('w2', 'casoni_istat.pdf')], total: 3 };
    await act(() => client.invalidateQueries({ queryKey: ['documents'] }));
    await act(() => router.navigate(-1));
    const region = await screen.findByRole('region', { name: 'Da controllare' });
    await listed();
    expect(within(region).queryByText('offerta_estate')).toBeNull();
    expect(within(region).getByText('3')).toBeTruthy();
    await waitFor(() => {
      expect(scroller().scrollTop).toBe(240);
    });
  });
});

describe('the column and its views', () => {
  it('says it could not read the views, and tries again', async () => {
    const server = stubServer();
    server.views = [view('v1', 'Furgone', 'q=furgone')];
    const original = fetch;
    let failing = true;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) =>
      input === '/api/documents/views' && failing
        ? Promise.resolve(new Response('{}', { status: 503 }))
        : original(input, init),
    );
    renderDocuments('/documents');
    const alert = await within(await screen.findByRole('navigation')).findByRole('alert');
    expect(alert.textContent).toContain('Impossibile caricare l');
    failing = false;
    fireEvent.click(within(alert).getByRole('button', { name: 'Riprova' }));
    expect(await within(nav()).findByRole('link', { name: /Furgone/ })).toBeTruthy();
    expect(within(nav()).queryByRole('alert')).toBeNull();
  });

  it.each([
    ['the next view', 'Alfa', /^Beta/],
    ['the view before, after the last', 'Beta', /^Alfa/],
    ['the papers to check, after the only one', 'Sola', /^Da controllare/],
  ])('gives the focus to %s once a view is deleted', async (_to, deleted, next) => {
    const server = stubServer();
    let views = (deleted === 'Sola' ? ['Sola'] : ['Alfa', 'Beta']).map((name) =>
      view(name, name, 'q=x'),
    );
    server.views = views;
    const original = fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === 'DELETE') {
        views = views.filter((item) => item.id !== deleted);
        server.views = views;
      }
      return original(input, init);
    });
    renderDocuments('/documents');
    const menu = await screen.findByRole('button', { name: `Altre opzioni: ${deleted}` });
    menu.focus();
    fireEvent.keyDown(menu, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Elimina' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Conferma' }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: `Altre opzioni: ${deleted}` })).toBeNull();
    });
    await waitFor(() => {
      expect(document.activeElement).toBe(within(nav()).getByRole('link', { name: next }));
    });
  });
});
