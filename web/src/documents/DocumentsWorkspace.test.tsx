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
    renderDocuments('/documents/library?display=table');
    const suggested = (await screen.findByText('fattura_2026_044.pdf')).closest('.wx-row');
    if (!(suggested instanceof HTMLElement)) throw new Error('no row for the suggested invoice');
    expect(within(suggested).getByRole('button', { name: 'Fattura' })).toBeTruthy();
    expect(within(suggested).getByText('14/04/2026')).toBeTruthy();
    expect(within(suggested).queryByText(/regola|estrattore/)).toBeNull();
    expect(within(suggested).getByText('Da controllare')).toBeTruthy();
    const reviewed = screen.getByText('fattura_2026_031.pdf').closest('.wx-row');
    if (!(reviewed instanceof HTMLElement)) throw new Error('no row for the reviewed invoice');
    expect(within(reviewed).getByRole('button', { name: 'Gialli Import' })).toBeTruthy();
    expect(within(reviewed).getByText('27/03/2026')).toBeTruthy();
    expect(within(reviewed).getByText('Rivisto')).toBeTruthy();
    expect(screen.getByText('24 documenti')).toBeTruthy();
  });

  it('says "Da controllare" of the papers that list holds, and of no other', async () => {
    await act(() => i18n.changeLanguage('it'));
    const { library } = stubServer();
    const [first, second] = PAGE.rows;
    if (!first || !second) throw new Error('Missing document fixture');
    const { reviewed_at: _one, ...guessed } = first;
    const { reviewed_at: _two, ...waiting } = second;
    // A guess on a paper the fill passed by is not a paper in that list.
    const unread = { ...guessed, needs_review: true, fill: 'skipped' as const };
    const filled = { ...waiting, needs_review: false, fill: 'filled' as const };
    library.page = { ...PAGE, rows: [unread, filled] };
    renderDocuments('/documents/library?display=table');
    const row = async (name: string) =>
      (await screen.findByText(name)).closest<HTMLElement>('.wx-row') ?? document.body;
    expect(within(await row(filled.file_name)).getByText('Da controllare')).toBeTruthy();
    expect(within(await row(unread.file_name)).queryByText('Da controllare')).toBeNull();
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
    await screen.findByText('fattura_2026_044', { selector: '[data-title]' });
    fireEvent.click(screen.getByRole('button', { name: 'Corrispondente' }));
    const menu = await screen.findByRole('dialog', { name: 'Corrispondente' });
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
    renderDocuments('/documents/library?display=table');
    const reviewed = (await screen.findByText('fattura_2026_031.pdf')).closest('.wx-row');
    if (!(reviewed instanceof HTMLElement)) throw new Error('no row');
    fireEvent.click(within(reviewed).getByRole('button', { name: 'Gialli Import' }));
    await waitFor(() => {
      expect(lists.at(-1)?.getAll('counterparty')).toEqual(['c-gialli']);
    });
    expect(screen.getByRole('button', { name: /Corrispondente: Gialli Import/ })).toBeTruthy();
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
      await screen.findByText('fattura_2026_044', { selector: '[data-title]' });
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
    expect(await screen.findByText('Qui non c’è ancora nessun documento.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Chiedi ad Aura' })).toBeNull();
  });
});
