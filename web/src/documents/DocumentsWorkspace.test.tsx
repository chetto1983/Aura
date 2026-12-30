import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { PAGE, renderDocuments, stubServer } from './documentsTestServer';
import i18n from '@/i18n/i18n';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('DocumentsWorkspace', () => {
  it('shows each value under its column, with no mark for who set it', async () => {
    await act(() => i18n.changeLanguage('it'));
    stubServer();
    renderDocuments();
    const suggested = (await screen.findByText('fattura_2026_044.pdf')).closest('.wx-row');
    if (!(suggested instanceof HTMLElement)) throw new Error('no row for the suggested invoice');
    expect(within(suggested).getByRole('button', { name: 'Fattura' })).toBeTruthy();
    expect(within(suggested).getByText('14/04/2026')).toBeTruthy();
    expect(within(suggested).queryByText(/regola|estrattore/)).toBeNull();
    expect(within(suggested).getByText('Da rivedere')).toBeTruthy();
    const reviewed = screen.getByText('fattura_2026_031.pdf').closest('.wx-row');
    if (!(reviewed instanceof HTMLElement)) throw new Error('no row for the reviewed invoice');
    expect(within(reviewed).getByRole('button', { name: 'Gialli Import' })).toBeTruthy();
    expect(within(reviewed).getByText('27/03/2026')).toBeTruthy();
    expect(within(reviewed).getByText('Rivisto')).toBeTruthy();
    expect(screen.getByText('24 documenti')).toBeTruthy();
  });

  it('shows a name on no list yet without its prefix', async () => {
    await act(() => i18n.changeLanguage('it'));
    const { library } = stubServer();
    const invoice = PAGE.rows[1];
    if (!invoice) throw new Error('Missing document fixture');
    const proposed = {
      field: 'counterparty',
      value_key: 'new:Verdi SpA',
      set_by: 'extractor',
      accepted: false,
      set_at: '2026-10-18T10:00:00Z',
    };
    library.page = { ...PAGE, rows: [{ ...invoice, values: [proposed] }] };
    renderDocuments();
    expect(await screen.findByText('Verdi SpA')).toBeTruthy();
    expect(document.body.textContent).not.toMatch(/new:|suggerita/);
  });

  it('counts each value of a list in the result, with Include, Exclude and Non assegnata', async () => {
    await act(() => i18n.changeLanguage('it'));
    const { lists } = stubServer();
    renderDocuments();
    await screen.findByText('fattura_2026_044.pdf');
    fireEvent.click(screen.getByRole('button', { name: 'Controparte' }));
    const menu = await screen.findByRole('dialog', { name: 'Controparte' });
    expect(within(menu).getByRole('checkbox', { name: /Non assegnata\s*3/ })).toBeTruthy();
    expect(within(menu).getByRole('checkbox', { name: /Gialli Import\s*9/ })).toBeTruthy();
    fireEvent.click(within(menu).getByRole('checkbox', { name: /Gialli Import/ }));
    await waitFor(() => {
      expect(lists.at(-1)?.getAll('counterparty')).toEqual(['c-gialli']);
    });
    fireEvent.click(within(menu).getByRole('radio', { name: 'Escludi' }));
    fireEvent.click(within(menu).getByRole('checkbox', { name: /Rossi SRL/ }));
    await waitFor(() => {
      expect(lists.at(-1)?.getAll('counterparty_not')).toEqual(['c-rossi']);
    });
    fireEvent.click(within(menu).getByRole('checkbox', { name: /Non assegnata/ }));
    await waitFor(() => {
      expect(lists.at(-1)?.getAll('unassigned')).toEqual(['counterparty']);
    });
  });

  it('filters by a value clicked in a row, and Azzera filtri clears every filter', async () => {
    await act(() => i18n.changeLanguage('it'));
    const { lists } = stubServer();
    renderDocuments();
    const reviewed = (await screen.findByText('fattura_2026_031.pdf')).closest('.wx-row');
    if (!(reviewed instanceof HTMLElement)) throw new Error('no row');
    fireEvent.click(within(reviewed).getByRole('button', { name: 'Gialli Import' }));
    await waitFor(() => {
      expect(lists.at(-1)?.getAll('counterparty')).toEqual(['c-gialli']);
    });
    expect(screen.getByRole('button', { name: /Controparte: Gialli Import/ })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Azzera filtri' }));
    await waitFor(() => {
      expect(lists.at(-1)?.getAll('counterparty')).toEqual([]);
    });
  });

  it.each(['', '&search_mode=name', '&search_mode=content'])(
    'searches the name and the text at once, with no mode to choose, from an address with "%s"',
    async (mode) => {
      await act(() => i18n.changeLanguage('it'));
      const { lists } = stubServer();
      renderDocuments(`/documents/library?q=fattura${mode}`);
      await screen.findByText('fattura_2026_044.pdf');
      const asked = lists.find((params) => params.get('q') === 'fattura');
      expect(asked).toBeDefined();
      expect(asked?.has('search_mode')).toBe(false);
      expect(screen.queryByRole('combobox', { name: 'Cerca in' })).toBeNull();
    },
  );

  it('says what it did not find, and hands the question to Aura', async () => {
    await act(() => i18n.changeLanguage('it'));
    const { library } = stubServer();
    library.page = { rows: [], total: 0, facets: {} };
    const { onAskAura } = renderDocuments('/documents/library?q=%20zefiro%20');
    expect(
      await screen.findByRole('heading', { name: 'Nessun documento con «zefiro»' }),
    ).toBeTruthy();
    expect(onAskAura).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Chiedi ad Aura' }));
    expect(onAskAura.mock.calls).toEqual([
      ['Nei miei documenti non trovo «zefiro». Mi aiuti a cercarlo?'],
    ]);
  });

  it('offers no question about an empty library, or about spaces', async () => {
    await act(() => i18n.changeLanguage('it'));
    const { library } = stubServer();
    library.page = { rows: [], total: 0, facets: {} };
    renderDocuments('/documents/library?q=%20%20');
    expect(await screen.findByText('Nessun documento corrisponde a questa vista.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Chiedi ad Aura' })).toBeNull();
  });

  it('counts the documents to review, and shows them on a click', async () => {
    await act(() => i18n.changeLanguage('it'));
    const { lists } = stubServer(7);
    renderDocuments();
    const counter = await screen.findByRole('button', { name: /Suggerimenti\s*7/ });
    expect(counter.getAttribute('aria-pressed')).toBe('false');
    fireEvent.click(counter);
    await waitFor(() => {
      expect(lists.at(-1)?.get('needs_review')).toBe('true');
    });
    expect(counter.getAttribute('aria-pressed')).toBe('true');
  });
});
