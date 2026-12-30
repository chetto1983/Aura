import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PAGE, renderDocuments, startSelecting, stubServer } from './documentsTestServer';
import type { DocumentRow } from './documentsApi';
import i18n from '@/i18n/i18n';
import { PHONE_QUERY } from '@/shell/breakpoints';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  localStorage.clear();
  vi.unstubAllGlobals();
});

function phone() {
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      matches: query === PHONE_QUERY,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  );
}

const value = (field: string, key: string) => ({
  field,
  value_key: key,
  set_by: 'classifier',
  accepted: false,
  evidence: 'any "Fattura"',
  set_at: '2026-10-18T10:00:00Z',
});

function paper(over: Partial<DocumentRow>): DocumentRow {
  const first = PAGE.rows[0];
  if (!first) throw new Error('Missing document fixture');
  return { ...first, ...over };
}

async function card(title: string): Promise<HTMLElement> {
  const item = (await screen.findByText(title, { selector: '[data-title]' })).closest('li');
  if (!item) throw new Error(`no paper named ${title}`);
  return item;
}

const lines = (item: HTMLElement) =>
  Array.from(item.querySelectorAll('[data-line]'), (line) => line.textContent);

describe.each(['computer', 'phone'])('a paper on the %s', (device) => {
  beforeEach(() => {
    if (device === 'phone') phone();
  });

  it('says who it is from, its name without the ending, then its type and day', async () => {
    stubServer();
    renderDocuments();
    const item = await card('fattura_2026_031');
    await waitFor(() => {
      expect(lines(item)).toEqual(['Gialli Import', 'fattura_2026_031', 'Fattura · 27 mar 2026']);
    });
    const shown = item.querySelectorAll('[data-line]');
    expect(shown[0]?.className).toContain('font-semibold');
    expect(shown[1]?.className).not.toContain('font-semibold');
  });

  it('puts the name in bold with no correspondent, and says only what is known', async () => {
    const { library } = stubServer();
    library.page = {
      ...PAGE,
      rows: [
        paper({ id: 'a', file_name: 'solo.il.nome.pdf', values: [] }),
        paper({ id: 'b', file_name: '.env', values: [value('document_date', '2026-06-03')] }),
        paper({ id: 'c', file_name: 'verbale n.12', values: [value('type', 'new:Lettera')] }),
      ],
    };
    renderDocuments();
    expect(lines(await card('solo.il.nome'))).toEqual(['solo.il.nome']);
    const env = await card('.env');
    expect(lines(env)).toEqual(['.env', '3 giu 2026']);
    expect(env.querySelector('[data-title]')?.className).toContain('font-semibold');
    expect(lines(await card('verbale n.12'))).toEqual(['verbale n.12', 'Lettera']);
    expect(document.body.textContent).not.toMatch(/new:|classifier|any "|2026-10-18/);
  });

  it('prints a date it cannot read as it is, and keeps the list', async () => {
    const { library } = stubServer();
    library.page = { ...PAGE, rows: [paper({ values: [value('document_date', '2026/06/03')] })] };
    renderDocuments();
    expect(lines(await card('fattura_2026_031'))).toEqual(['fattura_2026_031', '2026/06/03']);
  });

  it('shows an unknown value by words, never by its key', async () => {
    const { library } = stubServer();
    library.page = {
      ...PAGE,
      rows: [paper({ values: [value('counterparty', 't-gone'), value('tag', 'g-gone')] })],
    };
    renderDocuments();
    const item = await card('fattura_2026_031');
    expect(item.textContent).toContain('etichetta sconosciuta');
    expect(item.textContent).not.toMatch(/t-gone|g-gone/);
  });
});

describe('the pictures', () => {
  it('are the first view, with the tags on the picture', async () => {
    const { library } = stubServer();
    library.page = { ...PAGE, rows: [paper({ file_type: 'pdf' })] };
    renderDocuments();
    const item = await card('fattura_2026_031');
    expect(document.querySelector('.wx-grid')).toBeNull();
    const picture = item.querySelector<HTMLElement>('[data-picture]');
    if (!picture) throw new Error('no picture');
    expect(await within(picture).findByText('ricambi')).toBeTruthy();
    expect(picture.querySelector('img')?.getAttribute('src')).toContain('/d1/thumbnail?v=');
    expect(within(item).queryByRole('checkbox')).toBeNull();
    expect(within(item).queryByText('Rivisto')).toBeNull();
  });

  it('name a paper by who it is from and what it is, and its tags last', async () => {
    stubServer();
    renderDocuments();
    const item = await card('fattura_2026_031');
    await within(item).findByText('ricambi');
    const read = item.querySelector('button')?.textContent ?? '';
    expect(read.indexOf('Gialli Import')).toBeLessThan(read.indexOf('fattura_2026_031'));
    expect(read.indexOf('27 mar 2026')).toBeLessThan(read.indexOf('ricambi'));
  });

  it('draw a tag with an edge, which a scanned page does not hide', async () => {
    stubServer();
    renderDocuments();
    const tag = await screen.findByText('ricambi', { selector: '[data-picture] span' });
    expect(tag.className).toContain('border-border-strong');
    expect(tag.className).toContain('bg-surface ');
  });

  it('keep a 44 px target with a smaller disc behind the box', async () => {
    stubServer();
    renderDocuments();
    await card('fattura_2026_031');
    await startSelecting();
    const box = screen.getByRole('checkbox', { name: 'Seleziona fattura_2026_031.pdf' });
    expect(box.className).toContain('h-[44px] w-[44px]');
    expect(box.className).toContain('before:inset-2');
    expect(box.className).not.toMatch(/(^| )bg-surface/);
  });

  it('show two tags and count the rest', async () => {
    const { library } = stubServer();
    const values = ['new:Uno', 'new:Due', 'new:Tre', 'new:Quattro'].map((key) => value('tag', key));
    library.page = { ...PAGE, rows: [paper({ values })] };
    renderDocuments();
    const picture = (await card('fattura_2026_031')).querySelector('[data-picture]');
    expect(picture?.textContent).toContain('Uno');
    expect(picture?.textContent).toContain('+2');
    expect(picture?.textContent).toContain('Tre, Quattro');
  });

  it('reload a revised picture, and clear a failure of the revision before', async () => {
    const { library } = stubServer();
    library.page = { ...PAGE, rows: [paper({ file_type: 'pdf', raw_sha256: 'first' })] };
    const { client } = renderDocuments();
    const item = await card('fattura_2026_031');
    const picture = item.querySelector('img');
    if (!picture) throw new Error('no picture');
    fireEvent.error(picture);
    expect(item.querySelector('img')).toBeNull();
    expect(within(item).getByText('PDF')).toBeTruthy();
    library.page = { ...PAGE, rows: [paper({ file_type: 'pdf', raw_sha256: 'second' })] };
    await act(() => client.invalidateQueries({ queryKey: ['documents'] }));
    await waitFor(() => {
      expect(document.querySelector('li img')?.getAttribute('src')).toContain('v=second');
    });
  });

  it('show a file that has no picture by its kind', async () => {
    const { library } = stubServer();
    library.page = { ...PAGE, rows: [paper({ file_type: 'text', file_name: 'appunti.md' })] };
    renderDocuments();
    const item = await card('appunti');
    expect(item.querySelector('img')).toBeNull();
    expect(within(item).getByText('Testo')).toBeTruthy();
  });

  it('keep a failed picture failed when the mode changes', async () => {
    const { library } = stubServer();
    library.page = { ...PAGE, rows: [paper({ file_type: 'pdf' })] };
    renderDocuments();
    const item = await card('fattura_2026_031');
    const picture = item.querySelector('img');
    if (!picture) throw new Error('no picture');
    fireEvent.error(picture);
    await startSelecting();
    expect(document.querySelector('li img')).toBeNull();
  });

  it('open the paper on a tap', async () => {
    stubServer();
    const { router } = renderDocuments();
    fireEvent.click(await screen.findByText('fattura_2026_044', { selector: '[data-title]' }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/documents/document/d2');
    });
  });

  it('are picked by a tap while selecting, and do not open', async () => {
    stubServer();
    const { router } = renderDocuments();
    await card('fattura_2026_044');
    await startSelecting();
    const box = screen.getByRole('checkbox', { name: 'Seleziona fattura_2026_044.pdf' });
    fireEvent.click(screen.getByText('fattura_2026_044', { selector: '[data-title]' }));
    expect(box.getAttribute('aria-checked')).toBe('true');
    expect(screen.getByRole('heading', { name: '1 selezionato' })).toBeTruthy();
    expect(router.state.location.pathname).toBe('/documents/library');
  });
});

describe('the phone', () => {
  beforeEach(phone);

  it('is the list with small pictures, whatever view the address names', async () => {
    stubServer();
    renderDocuments('/documents/library?display=table');
    const item = await card('fattura_2026_031');
    expect(document.querySelector('.wx-grid')).toBeNull();
    expect(item.querySelector('[data-picture]')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Schede' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Tabella' })).toBeNull();
  });
});
