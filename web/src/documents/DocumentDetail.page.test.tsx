import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DocumentDetail, FieldValue } from './documentsApi';
import { renderDetail, renderDocuments, urlOf } from './documentsTestServer';
import {
  button,
  choose,
  detail,
  inbox,
  library,
  onPhone,
  openMore,
  ready,
  title,
  waiting,
} from './openDocumentTest';
import { showPdf } from './pdfView';
import i18n from '@/i18n/i18n';
import { closeRequest, liveWatchers, stubCloseWatcher } from '@/shell/__tests__/closeWatcherStub';
import { switchableMatchMedia } from '@/test/mediaQuery';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});
afterEach(() => {
  vi.unstubAllGlobals();
});

const entries = (menu: HTMLElement) =>
  within(menu)
    .getAllByRole('menuitem')
    .map((item) => item.textContent);
const historyLines = () =>
  screen
    .findByRole('list', { name: 'Storico' })
    .then((list) => within(list).getAllByRole('listitem'))
    .then((items) => items.map((item) => item.textContent));
const isBefore = (first: Element, second: Element) =>
  Boolean(first.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING);

describe('the open document on a computer', () => {
  it('has the title without its ending, the fields in order and the paper beside them', async () => {
    waiting();
    renderDocuments(inbox('d2'));
    const heading = await title('fattura_2026_044');
    expect(heading.getAttribute('title')).toBe('fattura_2026_044.pdf');
    await screen.findByRole('combobox', { name: 'Corrispondente' });
    const fields = [
      screen.getByRole('combobox', { name: 'Corrispondente' }),
      screen.getByRole('combobox', { name: 'Tipo' }),
      screen.getByLabelText('Data'),
      screen.getByRole('combobox', { name: 'Aggiungi un’etichetta' }),
      screen.getByLabelText('Numero fattura'),
      screen.getByRole('combobox', { name: 'Stato' }),
    ];
    expect(fields.slice(1).every((field, i) => isBefore(fields[i] as Element, field))).toBe(true);
    expect(screen.getByRole('region', { name: 'Foglio' })).toBeTruthy();
    expect(screen.queryByText(/Nome file archiviato|Anteprima/)).toBeNull();
    // The column of the lists is not beside it.
    expect(screen.queryByRole('navigation', { name: 'Navigazione documenti' })).toBeNull();
  });

  it('has four tabs, and the similar papers behind "…"', async () => {
    waiting();
    renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    expect(screen.getAllByRole('tab').map((tab) => tab.textContent)).toEqual([
      'Dettagli',
      'Testo',
      'Note',
      'Storico',
    ]);
    expect(entries(await openMore())).toEqual(['Documenti simili', 'Modifica']);
    fireEvent.click(screen.getByRole('menuitem', { name: 'Documenti simili' }));
    const similar = await screen.findByRole('dialog', { name: 'Documenti simili' });
    expect(await within(similar).findByRole('link', { name: 'ddt_2026_118.pdf' })).toBeTruthy();
  });

  it('puts the editor in the paper’s place from "…", and holds what was typed in it', async () => {
    waiting();
    renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    await choose('Modifica');
    const frame = await waitFor(() => {
      const found = document.querySelector('iframe');
      if (!found) throw new Error('Missing the editor');
      return found;
    });
    act(() => {
      window.dispatchEvent(
        new MessageEvent('message', {
          origin: location.origin,
          source: frame.contentWindow,
          data: { type: 'pdfcraft:dirty', dirty: true },
        }),
      );
    });
    await ready('Salta');
    fireEvent.click(button('Salta'));
    expect(await screen.findByRole('dialog', { name: 'Chiudere senza salvare?' })).toBeTruthy();
  });

  it('offers "Salva" and "Annulla modifiche" only once something changed', async () => {
    const { writes } = waiting();
    renderDocuments(inbox('d2'));
    fireEvent.change(await screen.findByLabelText('Data', undefined, { timeout: 10_000 }), {
      target: { value: '2026-04-15' },
    });
    await choose('Annulla modifiche');
    expect(screen.getByLabelText('Data')).toHaveProperty('value', '2026-04-14');
    expect(screen.queryByRole('button', { name: 'Salva' })).toBeNull();
    fireEvent.change(screen.getByLabelText('Data'), { target: { value: '2026-04-16' } });
    fireEvent.click(button('Salva'));
    await waitFor(() => {
      expect(writes.map((w) => `${w.method} ${w.path}`)).toEqual(['PATCH /api/documents/d2']);
    });
    // It saves and stays.
    expect(screen.getByRole('heading', { name: 'fattura_2026_044' })).toBeTruthy();
  });

  it('shows no "Va bene, avanti" on a confirmed paper, but the arrows', async () => {
    const server = waiting();
    const confirmed: DocumentDetail = {
      ...detail('d2'),
      id: 'd1',
      file_name: 'fattura_2026_031.pdf',
      reviewed_at: '2026-10-18T11:00:00Z',
    };
    server.held.set('d1', confirmed);
    server.rows = [confirmed, detail('d2')];
    server.publish();
    const { router } = renderDocuments(library('d1'));
    await title('fattura_2026_031');
    expect(screen.queryByRole('button', { name: 'Va bene, avanti' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Salta' })).toBeNull();
    expect(button('Documento precedente')).toHaveProperty('disabled', true);
    await ready('Documento successivo');
    fireEvent.click(button('Documento successivo'));
    await title('fattura_2026_044');
    expect(router.state.location.pathname).toBe('/documents/document/d2');
    // This one waits: no arrows.
    expect(screen.queryByRole('button', { name: 'Documento successivo' })).toBeNull();
    expect(button('Va bene, avanti')).toBeTruthy();
  });
});

describe('the dates of the paper', () => {
  const date = (key: string): FieldValue => ({
    field: 'document_date',
    value_key: key,
    set_by: 'extractor',
    accepted: false,
    set_at: '2026-10-18T10:00:00Z',
  });

  it('offers the others, one tap each, and the one it had once it is changed', async () => {
    const server = waiting();
    server.held.set('d2', {
      ...detail('d2'),
      guesses: [date('2026-03-04'), date('2025-04-28'), date('2026-04-14')],
    });
    renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    const others = await screen.findByRole('group', { name: 'Altre date trovate:' });
    const shown = () =>
      within(others)
        .getAllByRole('button')
        .map((item) => item.textContent);
    expect(shown()).toEqual(['4 mar', '28 apr 2025']);
    fireEvent.click(within(others).getByRole('button', { name: '4 mar' }));
    expect(screen.getByLabelText('Data')).toHaveProperty('value', '2026-03-04');
    expect(shown()).toEqual(['14 apr', '28 apr 2025']);
    expect(server.writes).toEqual([]);
  });
});

describe('the way back', () => {
  it('names the list, and the place and the number as they are now', async () => {
    waiting();
    renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    await screen.findByRole('button', { name: 'Da controllare · 1 di 3' });
    await ready('Va bene, avanti');
    fireEvent.click(button('Va bene, avanti'));
    await title('ddt_2026_118');
    await screen.findByRole('button', { name: 'Da controllare · 1 di 2' });
  });

  it('names a saved view, and leads to it', async () => {
    const { server } = waiting();
    server.views = [
      {
        id: 'v1',
        name: 'Fatture 2026',
        query: 'type=t-fattura&file_type=documents&sort=-indexed_at',
        display: 'cards',
        pinned: false,
        dashboard: false,
      },
    ];
    const { router } = renderDocuments(library('d3', '&type=t-fattura'));
    const back = await screen.findByRole(
      'button',
      { name: 'Fatture 2026 · 2 di 3' },
      { timeout: 10_000 },
    );
    fireEvent.click(back);
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/documents/library');
    });
    expect(router.state.location.search).toContain('type=t-fattura');
  });

  it('keeps the name of the whole list from a view that only shows it otherwise', async () => {
    const { server } = waiting();
    const view = { id: 'v1', pinned: false, dashboard: false, display: 'table' };
    server.views = [
      { ...view, name: 'In griglia', query: 'file_type=documents&sort=-indexed_at' },
      { ...view, id: 'v2', name: 'I miei', query: 'inbox=true&file_type=documents' },
    ];
    const { unmount } = renderDocuments(library('d3'));
    expect(
      await screen.findByRole('button', { name: 'Tutti · 2 di 3' }, { timeout: 10_000 }),
    ).toBeTruthy();
    unmount();
    renderDocuments(inbox('d3'));
    expect(
      await screen.findByRole('button', { name: 'Da controllare · 2 di 3' }, { timeout: 10_000 }),
    ).toBeTruthy();
  });

  it('has the name alone when the place cannot be read', async () => {
    const server = waiting();
    server.refuse = (_, path) => (path.endsWith('/neighbors') ? 500 : undefined);
    renderDocuments(library('d2'));
    await title('fattura_2026_044');
    await screen.findByText('Impossibile caricare i risultati adiacenti.');
    expect(button('Tutti')).toBeTruthy();
  });

  it.each([
    [404, 'Questo documento non c’è più.'],
    [503, 'Impossibile aprire il documento.'],
  ])(
    'is there while the document cannot be opened (%i), and leads to its list',
    async (status, says) => {
      const server = waiting();
      server.refuse = (_, path) => (path === '/api/documents/d3' ? status : undefined);
      const { router } = renderDocuments(inbox('d2'));
      await title('fattura_2026_044');
      await ready('Va bene, avanti');
      fireEvent.click(button('Va bene, avanti'));
      await screen.findByText(says);
      fireEvent.click(button('Da controllare'));
      await waitFor(() => {
        expect(router.state.location.pathname).toBe('/documents/inbox');
      });
    },
  );

  it('goes from any paper walked to with one press of Back to the list left behind', async () => {
    waiting();
    const { router } = renderDocuments('/documents');
    const strip = await screen.findByRole(
      'region',
      { name: 'Da controllare' },
      { timeout: 10_000 },
    );
    fireEvent.click(within(strip).getByRole('button', { name: /fattura_2026_044/ }));
    await title('fattura_2026_044');
    await ready('Salta');
    fireEvent.click(button('Salta'));
    await title('ddt_2026_118');
    await act(async () => {
      await router.navigate(-1);
    });
    expect(router.state.location.pathname).toBe('/documents');
  });
});

describe('walking the papers to check', () => {
  it('walks them from the strip, not the whole library', async () => {
    waiting();
    const { router } = renderDocuments('/documents');
    const strip = await screen.findByRole(
      'region',
      { name: 'Da controllare' },
      { timeout: 10_000 },
    );
    fireEvent.click(within(strip).getByRole('button', { name: /ddt_2026_118/ }));
    await screen.findByRole('button', { name: 'Da controllare · 2 di 3' });
    const address = new URLSearchParams(router.state.location.search);
    expect([address.get('from'), address.get('inbox')]).toEqual(['/documents/inbox', 'true']);
  });

  it('"Salta" leaves the paper as it is and opens the next; at the last it leads back', async () => {
    const { writes } = waiting();
    const { router } = renderDocuments(inbox('d3'));
    await title('ddt_2026_118');
    await ready('Salta');
    fireEvent.click(button('Salta'));
    await title('lettera_2026_007');
    await screen.findByRole('button', { name: 'Da controllare · 3 di 3' });
    await ready('Salta');
    // Not the double press the last step guards against.
    await new Promise((done) => setTimeout(done, 700));
    fireEvent.click(button('Salta'));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/documents/inbox');
    });
    expect(writes).toEqual([]);
  });

  it('"Va bene, avanti" on the last one confirms it and leads back', async () => {
    const { writes } = waiting();
    const { router } = renderDocuments(inbox('d4'));
    await title('lettera_2026_007');
    await ready('Va bene, avanti');
    fireEvent.click(button('Va bene, avanti'));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/documents/inbox');
    });
    expect(writes.map((w) => w.path)).toEqual(['/api/documents/d4/review']);
  });

  it('takes a double press as one: the next paper is not confirmed unseen', async () => {
    const { writes } = waiting();
    renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    await ready('Va bene, avanti');
    fireEvent.click(button('Va bene, avanti'));
    fireEvent.click(button('Va bene, avanti'));
    await title('ddt_2026_118');
    await ready('Va bene, avanti');
    fireEvent.click(button('Va bene, avanti'));
    await act(() => new Promise((done) => setTimeout(done, 50)));
    expect(writes.map((w) => w.path)).toEqual(['/api/documents/d2/review']);
    expect(screen.getByRole('heading', { name: 'ddt_2026_118' })).toBeTruthy();
  });

  it('counts no second press while the page it has left still stands', async () => {
    const { writes } = waiting();
    // On its own, the page stays mounted after it has asked for the next one.
    const { onOpen, onClose } = renderDetail('d2');
    await title('fattura_2026_044');
    await ready('Va bene, avanti');
    fireEvent.click(button('Va bene, avanti'));
    await waitFor(() => {
      expect(onOpen.mock.calls.length + onClose.mock.calls.length).toBe(1);
    });
    await ready('Va bene, avanti');
    fireEvent.click(button('Va bene, avanti'));
    await act(() => new Promise((done) => setTimeout(done, 50)));
    expect(writes.map((w) => w.path)).toEqual(['/api/documents/d2/review']);
  });

  it('says a paper is no longer there when it was deleted elsewhere, and leads back', async () => {
    const server = waiting();
    const { router } = renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    await ready('Salta');
    // The next one was read ahead: its fields are on the page before the server says it is gone.
    await act(() => new Promise((done) => setTimeout(done, 50)));
    server.rows = [detail('d2'), detail('d4')];
    server.publish();
    // Its place is no error: the server answers {} for a paper no list holds.
    server.refuse = (_method, path) => (path === '/api/documents/d3' ? 404 : undefined);
    fireEvent.click(button('Salta'));
    await title('ddt_2026_118');
    expect(await screen.findByText('Questo documento non c’è più.')).toBeTruthy();
    await ready('Salta');
    expect(button('Va bene, avanti')).toHaveProperty('disabled', true);
    fireEvent.click(button(/^Da controllare/));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/documents/inbox');
    });
  });

  it('still knows the next one after a saved change takes the paper off its list', async () => {
    const server = waiting();
    renderDocuments(library('d2', '&type=t-fattura'));
    await title('fattura_2026_044');
    await screen.findByRole('button', { name: 'Tutti · 1 di 3' });
    fireEvent.change(screen.getByLabelText('Data'), { target: { value: '2026-04-15' } });
    server.rows = [detail('d3'), detail('d4')];
    server.publish();
    fireEvent.click(button('Salva'));
    await screen.findByRole('button', { name: 'Tutti' });
    await ready('Salta');
    fireEvent.click(button('Salta'));
    await title('ddt_2026_118');
  });
});

describe('the open document on the phone', () => {
  beforeEach(onPhone);

  it('has the place in its bar, the paper, the fields, and the two buttons under them', async () => {
    waiting();
    renderDocuments(inbox('d2'));
    // The shell's bar is not there: the page's one h1 is the document.
    expect((await title('fattura_2026_044')).tagName).toBe('H1');
    expect(await screen.findByText('1 di 3')).toBeTruthy();
    expect(button('Da controllare · 1 di 3')).toBeTruthy();
    expect(screen.queryByRole('tab')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Navigazione documenti' })).toBeNull();
    const scroller = screen.getByRole('combobox', { name: 'Tipo' }).closest('[data-group]');
    expect(scroller?.contains(screen.getByRole('region', { name: 'Foglio' }))).toBe(true);
    // Outside what scrolls, so always in reach.
    expect(scroller?.contains(button('Va bene, avanti'))).toBe(false);
    expect(scroller?.contains(button('Salta'))).toBe(false);
  });

  it('holds everything else behind "…"', async () => {
    waiting();
    renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    expect(entries(await openMore())).toEqual([
      'Testo',
      'Note',
      'Storico',
      'Documenti simili',
      'Scarica',
      'Sposta nel cestino',
    ]);
    fireEvent.click(screen.getByRole('menuitem', { name: 'Storico' }));
    const sheet = await screen.findByRole('dialog', { name: 'Storico' });
    expect(within(sheet).getByRole('list', { name: 'Storico' })).toBeTruthy();
  });

  it('keeps a note half written when its sheet is closed', async () => {
    waiting();
    renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    await choose('Note');
    fireEvent.change(await screen.findByLabelText('Nuova nota'), {
      target: { value: 'Richiamare' },
    });
    fireEvent.keyDown(document, { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await choose('Note');
    expect(await screen.findByLabelText('Nuova nota')).toHaveProperty('value', 'Richiamare');
  });

  it('opens the paper on the whole screen with a tap, and closes it before the document', async () => {
    waiting();
    renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    fireEvent.click(button('Apri il foglio a tutto schermo'));
    const full = screen.getByRole('dialog', { name: 'fattura_2026_044' });
    expect(within(full).getByRole('region', { name: 'Foglio' })).toBeTruthy();
    fireEvent.keyDown(full, { key: 'Escape' });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('heading', { name: 'fattura_2026_044' })).toBeTruthy();
    expect(document.activeElement).toBe(button('Apri il foglio a tutto schermo'));
  });

  it('keeps the whole screen when the phone is turned', async () => {
    const media = switchableMatchMedia(true);
    vi.stubGlobal('matchMedia', media.matchMedia);
    waiting();
    renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    const paper = screen.getByRole('region', { name: 'Foglio' });
    fireEvent.click(button('Apri il foglio a tutto schermo'));
    act(() => {
      media.set(false);
    });
    const full = screen.getByRole('dialog', { name: 'fattura_2026_044' });
    expect(within(full).getByRole('region', { name: 'Foglio' })).toBe(paper);
    expect(within(full).queryByRole('link', { name: 'Scarica' })).toBeNull();
    fireEvent.click(within(full).getByRole('button', { name: 'Chiudi' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('link', { name: 'Scarica' })).toBeTruthy();
    // The button that opened it is gone with the phone's layout: the focus stays on the paper.
    expect(document.activeElement?.contains(paper)).toBe(true);
    expect(document.activeElement).not.toBe(document.body);
  });

  it('gives the phone’s Back to the whole screen first', async () => {
    stubCloseWatcher();
    waiting();
    const { router } = renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    expect(liveWatchers()).toHaveLength(0);
    fireEvent.click(button('Apri il foglio a tutto schermo'));
    expect(liveWatchers()).toHaveLength(1);
    act(closeRequest);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(router.state.location.pathname).toBe('/documents/document/d2');
    // The next one is the page's own: it leads back to the list.
    expect(liveWatchers()).toHaveLength(0);
  });
});

it.each([
  ['a computer', false],
  ['a phone', true],
])('offers no download of a file that is gone, on %s', async (_, phone) => {
  if (phone) onPhone();
  vi.mocked(showPdf).mockImplementationOnce(({ onFailed }) => {
    onFailed('gone');
    return { fit: () => undefined, close: () => undefined };
  });
  waiting();
  renderDocuments(inbox('d2'));
  await title('fattura_2026_044');
  await screen.findByText('Il file di questo documento non c’è più.');
  expect(screen.queryByRole('link', { name: 'Scarica' })).toBeNull();
  expect(entries(await openMore())).not.toContain('Scarica');
});

describe('the history in words', () => {
  const at = '2026-10-18T10:00:00Z';
  const event = (field: string, value_key: string, action: string, actor: string) =>
    ({ field, value_key, action, actor, at }) as DocumentDetail['history'][number];

  it('says who did what and on what day, with no key, source or score', async () => {
    const server = waiting();
    server.held.set('d2', {
      ...detail('d2'),
      reviewed_at: undefined as never,
      history: [
        event('type', 't-fattura', 'set', 'classifier'),
        event('document_date', '2026-04-14', 'set', 'extractor'),
        event('tag', 'g-ricambi', 'set', 'operator'),
        event('tag', 'g-ricambi', 'removed', 'operator'),
        event('counterparty', 'new:Verdi SpA', 'set', 'llm'),
        event('type', 't-gone', 'set', 'rule:t-gone'),
        event('custom:cf-gone', 'x', 'set', 'operator'),
        event('counterparty', 'c-gialli', 'set', 'copied'),
        event('source_key', 'archivio/fattura.pdf', 'moved', 'operator'),
        event('', '', 'reviewed', 'operator'),
        event('type', 't-fattura', 'set', 'somebody'),
      ],
    });
    renderDocuments(inbox('d2'));
    await title('fattura_2026_044');
    fireEvent.mouseDown(screen.getByRole('tab', { name: 'Storico' }), {
      button: 0,
      ctrlKey: false,
    });
    const day = '18 ott 2026';
    expect(await historyLines()).toEqual([
      `Tipo: Fattura, riconosciuto da Aura · ${day}`,
      `Data: 14 apr 2026, riconosciuta da Aura · ${day}`,
      `Etichetta: ricambi, messa da te · ${day}`,
      `Etichetta: ricambi, tolta da te · ${day}`,
      `Corrispondente: Verdi SpA (nuova), riconosciuto da Aura · ${day}`,
      `Tipo: una voce che non c’è più, messo da una regola · ${day}`,
      `Un campo che non c’è più: x, messo da te · ${day}`,
      `Corrispondente: Gialli Import, copiato da un altro documento · ${day}`,
      `Spostato da te · ${day}`,
      `Rivisto da te · ${day}`,
      `Tipo: Fattura, messo · ${day}`,
    ]);
  });
});

it('keeps "Va bene, avanti" off until the fields are there', async () => {
  waiting();
  const original = fetch;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
      urlOf(input).includes('/api/documents/labels')
        ? new Promise<Response>(() => undefined)
        : original(input, init),
    ),
  );
  renderDocuments(inbox('d2'));
  await title('fattura_2026_044');
  await ready('Salta');
  expect(button('Va bene, avanti')).toHaveProperty('disabled', true);
});
