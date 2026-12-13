import { useState } from 'react';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { FieldMenu } from './FieldMenu';
import { EMPTY_FILTER, type DocumentsFilter, type Label } from './documentsApi';
import { VirtualRows } from './VirtualRows';

const names = ["Caffè D'Angelo", 'Müller & Söhne 🚚', 'Rossi SRL', 'Zucchero Fratelli'];

// Names with accents, an apostrophe, an emoji and display names shared by several ids.
function need<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('the row is not in the page');
  return value;
}

const baseName = (i: number) => names[i % names.length] ?? '';

function counterparties(count: number): readonly Label[] {
  return Array.from({ length: count }, (_, i) => ({
    id: `c-${String(i)}`,
    kind: 'counterparty',
    name: i % 7 === 0 ? baseName(i) : `${baseName(i)} ${String(i)}`,
    match_algorithm: 'none',
    match_pattern: '',
    case_insensitive: true,
  }));
}

const LONG_NAME =
  'Studio Commercialista Rossi Bianchi e Associati Società tra Professionisti S.r.l.';
const LABELS = counterparties(5000);
const FACETS = {
  counterparty: Object.fromEntries(LABELS.map((l, i) => [l.id, i % 50])),
  unassigned: { counterparty: 12 },
};

function Menu({ labels }: { readonly labels: readonly Label[] }) {
  const [filter, setFilter] = useState<DocumentsFilter>(EMPTY_FILTER);
  return (
    <FieldMenu
      field="counterparty"
      label="Controparte"
      labels={labels}
      facets={FACETS}
      filter={filter}
      onChange={setFilter}
    />
  );
}

function openMenu(labels: readonly Label[] = LABELS) {
  render(<Menu labels={labels} />);
  fireEvent.click(screen.getByRole('button', { name: 'Controparte' }));
  return screen.getByRole('dialog', { name: 'Controparte' });
}

function scrollTo(list: HTMLElement, top: number) {
  const box = need(list.parentElement);
  box.scrollTop = top;
  fireEvent.scroll(box);
}

describe('VirtualRows in the counterparty menu', () => {
  it('draws only the rows in view of 5,000 labels', () => {
    const menu = openMenu();
    const rows = within(menu).getAllByRole('listitem');
    expect(rows.length).toBeGreaterThan(0);
    expect(rows.length).toBeLessThan(60);
  });

  it('tells a screen reader each row’s place and the list’s size', () => {
    const menu = openMenu();
    const [first, second] = within(menu).getAllByRole('listitem');
    expect(first?.getAttribute('aria-posinset')).toBe('1');
    expect(first?.getAttribute('aria-setsize')).toBe('5001');
    expect(second?.getAttribute('aria-posinset')).toBe('2');
    expect(menu.querySelector('#counterparty-unassigned')).toBeTruthy();
  });

  it('finds, by search, a name that was not drawn', () => {
    const menu = openMenu();
    expect(within(menu).queryByText('Zucchero Fratelli 4999')).toBeNull();
    fireEvent.change(within(menu).getByRole('textbox'), { target: { value: 'fratelli 4999' } });
    expect(within(menu).getByText('Zucchero Fratelli 4999')).toBeTruthy();
    const rows = within(menu).getAllByRole('listitem');
    expect(rows.at(-1)?.getAttribute('aria-setsize')).toBe('2');
  });

  it('keeps a ticked value ticked after scrolling away and back', () => {
    const menu = openMenu();
    const list = need(within(menu).getAllByRole('list')[0]);
    const NAME = 'Müller & Söhne 🚚 1';
    const box = () => within(menu).getByText(NAME).closest('li')?.querySelector('[role=checkbox]');
    fireEvent.click(need(box()));
    expect(box()?.getAttribute('aria-checked')).toBe('true');

    scrollTo(list, 44 * 3000);
    expect(within(menu).queryByText(NAME)).toBeNull();
    scrollTo(list, 0);
    expect(box()?.getAttribute('aria-checked')).toBe('true');
  });

  it('reaches rows that were not drawn with the arrow keys, Home and End', () => {
    const menu = openMenu();
    const first = need(within(menu).getAllByRole('checkbox')[0]);
    first.focus();
    fireEvent.keyDown(first, { key: 'End' });
    const last = need(
      within(menu)
        .getAllByRole('listitem')
        .find((row) => row.getAttribute('aria-posinset') === '5001'),
    );
    expect(last).toBeTruthy();
    expect(last.contains(document.activeElement)).toBe(true);

    fireEvent.keyDown(need(document.activeElement), { key: 'ArrowUp' });
    expect(document.activeElement?.closest('li')?.getAttribute('aria-posinset')).toBe('5000');
    fireEvent.keyDown(need(document.activeElement), { key: 'Home' });
    expect(document.activeElement?.closest('li')?.getAttribute('aria-posinset')).toBe('1');
    fireEvent.keyDown(need(document.activeElement), { key: 'ArrowDown' });
    expect(document.activeElement?.closest('li')?.getAttribute('aria-posinset')).toBe('2');
  });

  it('makes the list one Tab stop, held by the row last reached', () => {
    const menu = openMenu();
    const stops = () =>
      within(menu)
        .getAllByRole('checkbox')
        .filter((box) => box.getAttribute('tabindex') === '0');
    expect(stops()).toHaveLength(1);
    const first = need(within(menu).getAllByRole('checkbox')[0]);
    first.focus();
    fireEvent.keyDown(first, { key: 'End' });
    expect(stops()).toHaveLength(1);
    expect(stops()[0]?.closest('li')?.getAttribute('aria-posinset')).toBe('5001');
  });

  it('keeps the row that holds the Tab stop when it scrolls out of view', () => {
    const menu = openMenu();
    const list = need(within(menu).getAllByRole('list')[0]);
    const row = () =>
      within(menu)
        .getAllByRole('listitem')
        .find((item) => item.getAttribute('aria-posinset') === '4');
    need(need(row()).querySelector<HTMLElement>('[role=checkbox]')).focus();
    scrollTo(list, 44 * 3000);
    expect(row()).toBeTruthy();
    expect(row()?.contains(document.activeElement)).toBe(true);
  });

  it('moves a page with PageDown and PageUp', () => {
    const menu = openMenu();
    const first = need(within(menu).getAllByRole('checkbox')[0]);
    first.focus();
    fireEvent.keyDown(first, { key: 'PageDown' });
    expect(document.activeElement?.closest('li')?.getAttribute('aria-posinset')).toBe('7');
    fireEvent.keyDown(need(document.activeElement), { key: 'PageUp' });
    expect(document.activeElement?.closest('li')?.getAttribute('aria-posinset')).toBe('1');
  });

  it('draws one label and the unassigned row', () => {
    const one = openMenu(counterparties(1));
    expect(within(one).getAllByRole('listitem')).toHaveLength(2);
  });
});

describe('a long counterparty name in the filter menu', () => {
  it('keeps its full text, carries it as a title and wraps on two lines instead of truncating', () => {
    const [first] = counterparties(1);
    const long = { ...need(first), name: LONG_NAME };
    const menu = openMenu([long]);
    const name = within(menu).getByText(LONG_NAME);
    expect(name.getAttribute('title')).toBe(LONG_NAME);
    expect(name.className).toContain('line-clamp-2');
    expect(name.className).toContain('leading-tight');
    expect(name.className).not.toContain('truncate');
    expect(menu.className).toContain('w-96');
  });
});

describe('VirtualRows on its own', () => {
  it('draws no row for an empty list', () => {
    render(<VirtualRows items={[]} itemKey={String} renderRow={(item) => <span>{item}</span>} />);
    expect(screen.queryAllByRole('listitem')).toHaveLength(0);
  });
});
