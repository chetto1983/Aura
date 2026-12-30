import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  openViewMenu,
  PAGE,
  renderDocuments,
  startSelecting,
  stubServer,
} from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  localStorage.clear();
  vi.unstubAllGlobals();
});

const loaded = () => screen.findByText('fattura_2026_044', { selector: '[data-title]' });
const pick = (name: string) =>
  fireEvent.click(screen.getByRole('checkbox', { name: `Seleziona ${name}` }));
const title = (name: string) => screen.queryByRole('heading', { name });
const escape = (target: Element = document.body) => fireEvent.keyDown(target, { key: 'Escape' });
const focused = () => document.activeElement ?? document.body;

describe('the toolbar', () => {
  it('has the search, the four filters, the two views and one more button', async () => {
    stubServer();
    renderDocuments();
    await loaded();
    const search = screen.getByRole('searchbox', { name: 'Cerca nel titolo e nel testo' });
    expect(search.getAttribute('placeholder')).toBe('Cerca nel titolo e nel testo');
    expect(screen.getByRole('button', { name: 'Carica file' })).toBeTruthy();
    for (const name of ['Corrispondente', 'Tipo', 'Etichette', 'Data', 'Altre opzioni'])
      expect(screen.getByRole('button', { name })).toBeTruthy();
    const views = within(screen.getByRole('group', { name: 'Visualizzazione' }));
    expect(views.getByRole('button', { name: 'Schede' }).getAttribute('aria-pressed')).toBe('true');
    expect(views.getByRole('button', { name: 'Tabella' }).getAttribute('aria-pressed')).toBe(
      'false',
    );
    expect(document.body.textContent).not.toMatch(
      /Suggerimenti|Duplicati|Includi suggerimenti|Per pagina|Indicizzazione|Controparte/,
    );
    expect(screen.queryByRole('combobox')).toBeNull();
    expect(screen.queryByRole('checkbox')).toBeNull();
  });

  it('keeps the chosen view in the browser', async () => {
    stubServer();
    const first = renderDocuments();
    await loaded();
    fireEvent.click(screen.getByRole('button', { name: 'Tabella' }));
    await waitFor(() => {
      expect(document.querySelector('.wx-grid')).toBeTruthy();
    });
    expect(first.router.state.location.search).toContain('display=table');
    first.unmount();
    renderDocuments();
    expect(await screen.findByRole('button', { name: 'fattura_2026_044.pdf' })).toBeTruthy();
    expect(document.querySelector('.wx-grid')).toBeTruthy();
  });

  it('opens an old address: the list, and no filter nobody can see', async () => {
    const { lists } = stubServer();
    renderDocuments(
      '/documents/library?display=compact&needs_review=true&duplicates=true&include_unreviewed=false&limit=25&sort=indexed_at&search_mode=content',
    );
    expect(await screen.findByRole('button', { name: 'fattura_2026_044.pdf' })).toBeTruthy();
    expect(document.querySelector('.wx-grid')).toBeTruthy();
    const asked = lists[0];
    for (const key of ['needs_review', 'duplicates', 'include_unreviewed', 'search_mode'])
      expect(asked?.has(key), key).toBe(false);
    expect([asked?.get('limit'), asked?.get('sort')]).toEqual(['50', '-indexed_at']);
    expect(screen.queryByRole('button', { name: 'Azzera filtri' })).toBeNull();
  });

  it('orders from the more button, with a tick on the current order', async () => {
    const { lists } = stubServer();
    renderDocuments();
    await loaded();
    let menu = within(await openViewMenu());
    const orders = () =>
      menu.getAllByRole('menuitemradio').map((item) => item.getAttribute('aria-checked'));
    expect(menu.getAllByRole('menuitemradio').map((item) => item.textContent)).toEqual([
      'Più recenti',
      'Data del documento',
      'Titolo',
    ]);
    expect(orders()).toEqual(['true', 'false', 'false']);
    fireEvent.click(menu.getByRole('menuitemradio', { name: 'Data del documento' }));
    await waitFor(() => {
      expect(lists.at(-1)?.get('sort')).toBe('-document_date');
    });
    menu = within(await openViewMenu());
    expect(orders()).toEqual(['false', 'true', 'false']);
    fireEvent.click(menu.getByRole('menuitemradio', { name: 'Titolo' }));
    await waitFor(() => {
      expect(lists.at(-1)?.get('sort')).toBe('file_name');
    });
  });

  it('holds the file type, ticked, and marks the button when it narrows', async () => {
    const { lists } = stubServer();
    renderDocuments();
    await loaded();
    const menu = within(await openViewMenu());
    fireEvent.keyDown(menu.getByRole('menuitem', { name: 'Formato file' }), { key: 'ArrowRight' });
    const chosen = await screen.findByRole('menuitemradio', { name: 'Documenti' });
    expect(chosen.getAttribute('aria-checked')).toBe('true');
    fireEvent.click(screen.getByRole('menuitemradio', { name: 'Video' }));
    await waitFor(() => {
      expect(lists.at(-1)?.get('file_type')).toBe('video');
    });
    expect(screen.getByRole('button', { name: 'Altre opzioni' }).className).toContain('bg-info/10');
  });

  it('holds the custom filters, and in the table the custom columns', async () => {
    const { lists } = stubServer();
    renderDocuments();
    await loaded();
    let menu = within(await openViewMenu());
    expect(menu.queryByRole('menuitem', { name: 'Campi' })).toBeNull();
    const item = await menu.findByRole('menuitemcheckbox', { name: 'Filtri personalizzati' });
    expect(item.getAttribute('aria-checked')).toBe('false');
    fireEvent.click(item);
    const dialog = within(await screen.findByRole('dialog', { name: 'Filtri personalizzati' }));
    fireEvent.change(dialog.getByRole('textbox', { name: 'Numero fattura' }), {
      target: { value: 'Cedar' },
    });
    fireEvent.click(dialog.getByRole('button', { name: 'Applica' }));
    await waitFor(() => {
      expect(lists.at(-1)?.get('custom')).toContain('Cedar');
    });
    expect(screen.getByRole('button', { name: /Numero fattura: Cedar/ })).toBeTruthy();
    menu = within(await openViewMenu());
    expect(
      menu
        .getByRole('menuitemcheckbox', { name: 'Filtri personalizzati' })
        .getAttribute('aria-checked'),
    ).toBe('true');
    escape(focused());
    fireEvent.click(screen.getByRole('button', { name: 'Tabella' }));
    await waitFor(() => {
      expect(document.querySelector('.wx-grid')).toBeTruthy();
    });
    menu = within(await openViewMenu());
    fireEvent.keyDown(menu.getByRole('menuitem', { name: 'Campi' }), { key: 'ArrowRight' });
    fireEvent.click(await screen.findByRole('menuitemcheckbox', { name: 'Numero fattura' }));
    expect(localStorage.getItem('aura.documents.fields')).toContain('cf-numero');
  });

  it('never names a filter by an id', async () => {
    stubServer();
    const custom = '[{"field":"custom:cf-gone","operator":"eq","value":"x"}]';
    renderDocuments(`/documents/library?counterparty=c-gone&custom=${encodeURIComponent(custom)}`);
    expect(
      await screen.findByRole('button', { name: /Corrispondente: etichetta sconosciuta/ }),
    ).toBeTruthy();
    expect(document.body.textContent).not.toMatch(/c-gone|cf-gone/);
  });

  it('has the numbers of the pages on one line, between two named arrows', async () => {
    const { library } = stubServer();
    library.page = { ...PAGE, total: 120 };
    renderDocuments();
    const numbers = await screen.findByText('1–50 di 120');
    expect(numbers.className).toContain('whitespace-nowrap');
    fireEvent.click(screen.getByRole('button', { name: 'Pagina successiva' }));
    expect(await screen.findByText('51–100 di 120')).toBeTruthy();
  });
});

describe('selecting', () => {
  it('turns the title into the count, and the cross leaves the mode', async () => {
    stubServer();
    renderDocuments();
    await loaded();
    expect(title('Tutti i documenti')).toBeTruthy();
    await startSelecting();
    expect(title('0 selezionati')).toBeTruthy();
    expect(title('Tutti i documenti')).toBeNull();
    pick('fattura_2026_031.pdf');
    pick('fattura_2026_044.pdf');
    expect(title('2 selezionati')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Annulla selezione' }));
    expect(title('Tutti i documenti')).toBeTruthy();
    expect(screen.queryByRole('checkbox')).toBeNull();
    await startSelecting();
    expect(title('0 selezionati')).toBeTruthy();
  });

  it('ticks "Seleziona" while it is on, and leaves the mode from there', async () => {
    stubServer();
    renderDocuments();
    await loaded();
    await startSelecting();
    const item = within(await openViewMenu()).getByRole('menuitemcheckbox', { name: 'Seleziona' });
    expect(item.getAttribute('aria-checked')).toBe('true');
    fireEvent.click(item);
    await waitFor(() => {
      expect(screen.queryByRole('checkbox')).toBeNull();
    });
  });

  it('leaves the mode on Escape, but closes an open menu or dialog first', async () => {
    stubServer();
    renderDocuments();
    await loaded();
    await startSelecting();
    pick('fattura_2026_031.pdf');
    await openViewMenu();
    escape(focused());
    await waitFor(() => {
      expect(screen.queryByRole('menu')).toBeNull();
    });
    expect(title('1 selezionato')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Data' }));
    await screen.findByRole('dialog', { name: 'Data' });
    escape(focused());
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(title('1 selezionato')).toBeTruthy();
    escape();
    expect(title('Tutti i documenti')).toBeTruthy();
  });

  it('keeps the picked papers across pages and empties them on a changed filter', async () => {
    const { library } = stubServer();
    library.page = { ...PAGE, total: 120 };
    renderDocuments();
    await loaded();
    await startSelecting();
    pick('fattura_2026_031.pdf');
    fireEvent.click(screen.getByRole('button', { name: 'Pagina successiva' }));
    await screen.findByText('51–100 di 120');
    expect(title('1 selezionato')).toBeTruthy();
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'fattura' } });
    await waitFor(() => {
      expect(title('0 selezionati')).toBeTruthy();
    });
    expect(await screen.findAllByRole('checkbox', { name: /^Seleziona fattura/ })).toHaveLength(2);
  });

  it('picks in the table too, where a name picks instead of opening', async () => {
    stubServer();
    const { router } = renderDocuments('/documents/library?display=table');
    await screen.findByRole('button', { name: 'fattura_2026_044.pdf' });
    expect(screen.queryByRole('checkbox')).toBeNull();
    await startSelecting();
    fireEvent.click(await screen.findByRole('button', { name: 'fattura_2026_044.pdf' }));
    expect(title('1 selezionato')).toBeTruthy();
    expect(router.state.location.pathname).toBe('/documents/library');
  });
});

describe('nothing found', () => {
  it('does not blame the words when a filter may hide the paper', async () => {
    const { library } = stubServer();
    library.page = { rows: [], total: 0, facets: {} };
    renderDocuments('/documents/library?q=zefiro&type=t-fattura');
    const name = 'Con questi filtri, nessun documento con «zefiro»';
    expect(await screen.findByRole('heading', { name })).toBeTruthy();
  });
});
