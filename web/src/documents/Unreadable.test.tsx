import type { ICellProps } from '@svar-ui/react-grid';
import { act, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DocumentRow, UnreadableReason } from './documentsApi';
import { StatusCell } from './DocumentsCells';
import {
  DETAILS,
  PAGE,
  renderDetail,
  renderDocuments,
  stubServer,
  urlOf,
} from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});
afterEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('gives no tick to a confirmed paper that can no longer be read', () => {
  const row = { ...PAGE.rows[0], reviewed_at: '2026-12-30T10:00:00Z', unreadable: 'broken' };
  const cell = render(<StatusCell {...({ row } as unknown as ICellProps)} />);
  expect(cell.container.textContent).toBe('');
});

const WORDS: readonly (readonly [UnreadableReason, string, string])[] = [
  ['password', 'Ha una password, non riesco a leggerlo', 'It has a password, so I can’t read it'],
  ['empty', 'È vuoto', 'It’s empty'],
  ['broken', 'È rovinato, non riesco ad aprirlo', 'It’s damaged and I can’t open it'],
  ['no_text', 'Non ci ho trovato testo', 'I found no text in it'],
  [
    'too_long',
    'È una scansione di oltre 20 pagine, non riesco a leggerla',
    'It is a scan of more than 20 pages, I can’t read it',
  ],
  [
    'later',
    'Per ora non riesco a leggerlo. Riprovo più tardi.',
    'I can’t read it for now. I’ll try again later.',
  ],
];

const locked = (unreadable: UnreadableReason): DocumentRow => ({
  id: 'd-chiusa',
  source_key: 'chat/chiusa.pdf',
  file_name: 'chiusa.pdf',
  file_type: 'pdf',
  size_bytes: 2048,
  indexed_at: '2026-12-30 10:00:00.000',
  values: [],
  unreadable,
});

function listing(display: 'cards' | 'table') {
  localStorage.setItem('aura.documents.display', JSON.stringify(display));
  const server = stubServer();
  server.library.page = { ...PAGE, rows: [locked('password')], total: 1 };
  renderDocuments('/documents');
}

describe('a file that cannot be read', () => {
  it.each(WORDS)('says why on its card: %s', async (reason, it_, en) => {
    const server = stubServer();
    server.library.page = { ...PAGE, rows: [locked(reason)], total: 1 };
    renderDocuments('/documents');
    const name = await screen.findByText('chiusa', { selector: '[data-title]' });
    const card = name.closest('li');
    if (!card) throw new Error('no card');
    expect(within(card).getByText(it_)).toBeTruthy();
    // No picture is asked of a file that has none to show.
    expect(card.querySelector('img')).toBeNull();
    await act(() => i18n.changeLanguage('en'));
    expect(within(card).getByText(en)).toBeTruthy();
  });

  it('says why in the table', async () => {
    listing('table');
    expect(await screen.findByText('Ha una password, non riesco a leggerlo')).toBeTruthy();
  });

  it('is not marked to be checked in the table, whatever the old version held', () => {
    const row = { ...locked('password'), fill: 'filled' as const };
    const cell = (value: DocumentRow) =>
      render(<StatusCell {...({ row: value } as unknown as ICellProps)} />).container.textContent;
    expect(cell(row)).toBe('');
    const { unreadable: _, ...readable } = row;
    expect(cell(readable)).toBe('Da controllare');
  });

  it('asks for no check of a filled paper replaced by one that cannot be read', async () => {
    stubServer();
    const original = fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) =>
      urlOf(input).endsWith('/api/documents/d-chiusa')
        ? Promise.resolve(
            Response.json({ ...DETAILS.d2, ...locked('password'), fill: 'filled', history: [] }),
          )
        : original(input, init),
    );
    renderDetail('d-chiusa');
    await screen.findByRole('alert');
    expect(screen.queryByRole('button', { name: 'Va bene, avanti' })).toBeNull();
  });

  it.each(WORDS)('says why when it is opened, and can be downloaded: %s', async (reason, said) => {
    stubServer();
    const original = fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) =>
      urlOf(input).endsWith('/api/documents/d-chiusa')
        ? Promise.resolve(
            Response.json({ ...DETAILS.d2, ...locked(reason), duplicates: [], history: [] }),
          )
        : original(input, init),
    );
    const { container } = renderDetail('d-chiusa');
    const notice = await screen.findByRole('alert');
    expect(within(notice).getByText(said)).toBeTruthy();
    expect(within(notice).getByRole('link', { name: 'Scarica' })).toBeTruthy();
    expect(container.querySelector('img, canvas')).toBeNull();
    // Its name can be changed, as any paper's.
    expect(await screen.findByDisplayValue('chiusa')).toBeTruthy();
  });
});
