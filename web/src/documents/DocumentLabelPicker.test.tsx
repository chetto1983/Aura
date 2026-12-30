import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { renderDocuments } from './documentsTestServer';
import { button, inbox, onPhone, title, waiting } from './openDocumentTest';
import i18n from '@/i18n/i18n';
import { closeRequest, stubCloseWatcher } from '@/shell/__tests__/closeWatcherStub';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});
afterEach(() => {
  vi.unstubAllGlobals();
});

async function open() {
  const server = waiting();
  const view = renderDocuments(inbox('d2'));
  await title('fattura_2026_044');
  await screen.findByRole('combobox', { name: /^Corr/ });
  return { ...view, writes: server.writes };
}
const field = (name: string) => screen.getByRole('combobox', { name });

it.each([
  ['it', 'Corrispondente', 'Cerca o crea un corrispondente…'],
  ['it', 'Tipo', 'Cerca o crea un tipo…'],
  ['it', 'Aggiungi un’etichetta', 'Cerca o crea un’etichetta…'],
  ['en', 'Correspondent', 'Search or create a correspondent…'],
  ['en', 'Type', 'Search or create a type…'],
  ['en', 'Add a tag', 'Search or create a tag…'],
])('says in %s what the box of "%s" looks for', async (language, name, hint) => {
  await act(() => i18n.changeLanguage(language));
  await open();
  fireEvent.click(field(name));
  expect(await screen.findByPlaceholderText(hint)).toBeTruthy();
});

it('opens beside its field on a computer, ready to type', async () => {
  await open();
  fireEvent.click(field('Corrispondente'));
  const box = await screen.findByPlaceholderText('Cerca o crea un corrispondente…');
  await waitFor(() => {
    expect(document.activeElement).toBe(box);
  });
  expect(screen.queryByTestId('sheet-content')).toBeNull();
});

it('is a sheet on a phone, and brings no keyboard until its box is tapped', async () => {
  onPhone();
  await open();
  const opener = field('Corrispondente');
  opener.focus();
  fireEvent.click(opener);
  const sheet = await screen.findByRole('dialog', { name: 'Corrispondente' });
  expect(within(sheet).getByTestId('sheet-content')).toBeTruthy();
  // What the field says it controls is in the sheet.
  expect(
    sheet.querySelector(`#${CSS.escape(opener.getAttribute('aria-controls') ?? '')}`),
  ).not.toBeNull();
  expect(within(sheet).getByPlaceholderText('Cerca o crea un corrispondente…')).toBeTruthy();
  expect(document.activeElement?.matches('input, textarea')).toBe(false);
  expect(sheet.contains(document.activeElement)).toBe(true);
  fireEvent.click(within(sheet).getByRole('option', { name: 'Rossi SRL' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).toBeNull();
  });
  expect(field('Corrispondente').textContent).toBe('Rossi SRL');
  expect(document.activeElement).toBe(field('Corrispondente'));
});

it('starts each time from the whole list', async () => {
  onPhone();
  await open();
  fireEvent.click(field('Corrispondente'));
  const box = await screen.findByPlaceholderText('Cerca o crea un corrispondente…');
  fireEvent.change(box, { target: { value: 'ros' } });
  expect(screen.queryByRole('option', { name: 'Gialli Import' })).toBeNull();
  fireEvent.keyDown(document, { key: 'Escape' });
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).toBeNull();
  });
  fireEvent.click(field('Corrispondente'));
  expect(await screen.findByRole('option', { name: 'Gialli Import' })).toBeTruthy();
});

it('gives the phone’s Back to the sheet first', async () => {
  stubCloseWatcher();
  onPhone();
  const { router } = await open();
  fireEvent.click(field('Tipo'));
  await screen.findByRole('dialog', { name: 'Tipo' });
  act(closeRequest);
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(router.state.location.pathname).toBe('/documents/document/d2');
  expect(button('Va bene, avanti')).toBeTruthy();
});

it.each([false, true])('stands on the value the field holds (phone: %s)', async (phone) => {
  if (phone) onPhone();
  await open();
  fireEvent.click(field('Corrispondente'));
  fireEvent.click(await screen.findByRole('option', { name: 'Rossi SRL' }));
  await waitFor(() => {
    expect(screen.queryByRole('option')).toBeNull();
  });
  fireEvent.click(field('Corrispondente'));
  const chosen = await screen.findByRole('option', { name: 'Rossi SRL' });
  await waitFor(() => {
    expect(chosen.getAttribute('aria-selected')).toBe('true');
  });
  expect(
    screen.getByRole('option', { name: '— non assegnato —' }).getAttribute('aria-selected'),
  ).toBe('false');
});
