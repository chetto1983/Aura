import { act, fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { DocumentCards } from './DocumentCards';
import { PAGE } from './documentsTestServer';
import i18n from '@/i18n/i18n';

it('reloads revised thumbnails and clears a previous revision failure', async () => {
  await act(() => i18n.changeLanguage('en'));
  const first = PAGE.rows[0];
  if (!first) throw new Error('Missing document fixture');
  const row = { ...first, file_type: 'pdf' as const, raw_sha256: 'first' };
  const props = {
    names: {
      type: new Map<string, string>(),
      counterparty: new Map<string, string>(),
      tags: new Map<string, string>(),
    },
    cards: true,
    selection: {
      isSelected: () => false,
      toggle: vi.fn(),
      togglePage: vi.fn(),
      pageState: 'none' as const,
    },
    onOpen: vi.fn(),
  };
  const { rerender } = render(<DocumentCards {...props} rows={[row]} />);
  const before = screen.getByRole('img').getAttribute('src');
  fireEvent.error(screen.getByRole('img'));
  expect(screen.queryByRole('img')).toBeNull();
  expect(screen.getByText('PDF')).toBeTruthy();
  rerender(<DocumentCards {...props} rows={[{ ...row, raw_sha256: 'second' }]} />);
  expect(screen.getByRole('img').getAttribute('src')).not.toBe(before);
  expect(screen.getByRole('img').getAttribute('src')).toContain('v=second');
});

it.each([true, false])(
  'does not say of a row nobody reviewed that it waits (cards %s)',
  async (cards) => {
    await act(() => i18n.changeLanguage('it'));
    const first = PAGE.rows[1];
    if (!first) throw new Error('Missing document fixture');
    const { reviewed_at: _reviewed, ...row } = first;
    const list = (rows: (typeof first)[]) => (
      <DocumentCards
        rows={rows}
        names={{ type: new Map(), counterparty: new Map(), tags: new Map() }}
        cards={cards}
        selection={{
          isSelected: () => false,
          toggle: vi.fn(),
          togglePage: vi.fn(),
          pageState: 'none',
        }}
        onOpen={vi.fn()}
      />
    );
    const { rerender } = render(list([{ ...row, needs_review: false, values: [] }]));
    expect(screen.queryByText(/Da controllare|Da esaminare|Da rivedere/)).toBeNull();
    expect(screen.queryByText('Rivisto')).toBeNull();
    rerender(list([{ ...row, needs_review: false, reviewed_at: '2026-10-18T11:00:00Z' }]));
    expect(screen.getByText('Rivisto')).toBeTruthy();
  },
);

it('shows an unconfirmed value with no mark, and a new name without its prefix', async () => {
  await act(() => i18n.changeLanguage('it'));
  const first = PAGE.rows[1];
  if (!first) throw new Error('Missing document fixture');
  const value = (field: string, key: string) => ({
    field,
    value_key: key,
    set_by: 'classifier',
    accepted: false,
    evidence: 'any "Fattura"',
    set_at: '2026-10-18T10:00:00Z',
  });
  const row = {
    ...first,
    values: [value('type', 'new:Lettera'), value('counterparty', 't-gone')],
  };
  render(
    <DocumentCards
      rows={[row]}
      names={{ type: new Map(), counterparty: new Map(), tags: new Map() }}
      cards={false}
      selection={{
        isSelected: () => false,
        toggle: vi.fn(),
        togglePage: vi.fn(),
        pageState: 'none',
      }}
      onOpen={vi.fn()}
    />,
  );
  expect(screen.getByText('Lettera · etichetta sconosciuta')).toBeTruthy();
  expect(document.body.textContent).not.toMatch(/new:|classificatore|any "|t-gone/);
});
