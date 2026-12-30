import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { renderDocuments, stubServer } from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

const cold = { timeout: 10_000 };
const press = (key: string, target: Element = document.body, more: object = {}) => {
  fireEvent.keyDown(target, { key, ...more });
};

async function openSheet() {
  press('?', document.body, { shiftKey: true });
  return screen.findByRole('dialog', { name: 'Scorciatoie da tastiera' });
}

it('the sheet lists the list keys and the global ones in the library, and no detail key', async () => {
  stubServer();
  renderDocuments('/documents/library');
  await screen.findByRole('button', { name: /fattura_2026_044/ }, cold);
  const sheet = await openSheet();
  expect(within(sheet).getByText('Cerca nei documenti')).toBeTruthy();
  expect(within(sheet).getByText('Mostra le scorciatoie')).toBeTruthy();
  expect(within(sheet).queryByText('Documento precedente')).toBeNull();
  expect(within(sheet).queryByText('Torna alla lista')).toBeNull();
});

it('the sheet lists the detail keys on a document, and no list key', async () => {
  stubServer();
  renderDocuments('/documents/document/d2?from=%2Fdocuments%2Flibrary');
  await screen.findByRole('heading', { name: /fattura_2026_044/ }, cold);
  const sheet = await openSheet();
  expect(within(sheet).getByText('Documento precedente')).toBeTruthy();
  expect(within(sheet).getByText('Mostra le scorciatoie')).toBeTruthy();
  expect(within(sheet).queryByText('Cerca nei documenti')).toBeNull();
});

it('the list keys move the focus, and none fires while typing in the search', async () => {
  stubServer();
  renderDocuments('/documents/library');
  const first = await screen.findByRole('button', { name: /fattura_2026_031/ }, cold);
  const search = screen.getByRole('searchbox', { name: 'Cerca nel titolo e nel testo' });
  expect(search.getAttribute('aria-keyshortcuts')).toBe('/');
  press('/');
  expect(document.activeElement).toBe(search);
  press('j', search);
  press('?', search, { shiftKey: true });
  expect(document.activeElement).toBe(search);
  expect(screen.queryByRole('dialog')).toBeNull();
  search.blur();
  press('j');
  expect(document.activeElement).toBe(first);
  press('j', first);
  expect(document.activeElement).toBe(screen.getByRole('button', { name: /fattura_2026_044/ }));
  press('k', document.activeElement ?? document.body);
  expect(document.activeElement).toBe(first);
  press('k', first);
  expect(document.activeElement).toBe(first);
  const rows = document.querySelectorAll<HTMLElement>('[data-document-open]');
  const last = rows[rows.length - 1];
  last?.focus();
  press('j', last);
  expect(document.activeElement).toBe(last);
});

it('the detail keys step, and stay out of a field', async () => {
  stubServer();
  const { router } = renderDocuments('/documents/document/d2?from=%2Fdocuments%2Flibrary');
  await screen.findByRole('heading', { name: /fattura_2026_044/ }, cold);
  expect(screen.getByRole('button', { name: /^Tutti/ }).getAttribute('aria-keyshortcuts')).toBe(
    'Escape',
  );
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Salta' })).toHaveProperty('disabled', false);
  });
  const date = screen.getByLabelText('Data');
  const held = (date as HTMLInputElement).value;
  fireEvent.change(date, { target: { value: '2026-04-15' } });
  expect(screen.getByRole('button', { name: 'Salva' }).getAttribute('aria-keyshortcuts')).toBe(
    'Control+S Meta+S',
  );
  fireEvent.change(date, { target: { value: held } });
  const field = document.createElement('input');
  document.body.append(field);
  press('ArrowLeft', field);
  press('Escape', field);
  field.remove();
  expect(router.state.location.pathname).toBe('/documents/document/d2');
  press('ArrowLeft');
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/documents/document/d1');
  });
});

it('Escape on a document goes back to the list', async () => {
  stubServer();
  const { router } = renderDocuments('/documents/document/d2?from=%2Fdocuments%2Flibrary');
  await screen.findByRole('heading', { name: /fattura_2026_044/ }, cold);
  press('Escape');
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/documents/library');
  });
});
