import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { renderDetail, stubServer } from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

async function openNotes() {
  renderDetail('d2');
  await screen.findByRole('heading', { name: 'fattura_2026_044.pdf' });
  const tab = screen.getByRole('tab', { name: 'Note' });
  fireEvent.mouseDown(tab);
  fireEvent.click(tab);
  return screen.findByRole('tabpanel', { name: 'Note' });
}

it('a note renders as text: markup in it shows as written', async () => {
  stubServer();
  const panel = await openNotes();
  expect(await within(panel).findByText('<b>x</b>')).toBeTruthy();
  expect(panel.querySelector('b')).toBeNull();
});

it('a note is added, listed first, and deleted only after the confirmation', async () => {
  const { writes } = stubServer();
  const panel = await openNotes();
  const add = within(panel).getByRole('button', { name: 'Aggiungi nota' });
  expect(add).toHaveProperty('disabled', true);
  fireEvent.change(within(panel).getByLabelText('Nuova nota'), {
    target: { value: 'Richiamare Zanetti' },
  });
  fireEvent.click(add);
  await waitFor(() => {
    expect(within(panel).getAllByRole('listitem')[0]?.textContent).toContain('Richiamare Zanetti');
  });
  expect(writes[0]).toMatchObject({ method: 'POST', body: { text: 'Richiamare Zanetti' } });
  expect(within(panel).getByLabelText('Nuova nota')).toHaveProperty('value', '');

  const [newest] = within(panel).getAllByRole('button', { name: 'Elimina la nota' });
  if (newest === undefined) throw new Error('no delete button');
  fireEvent.click(newest);
  const dialog = await screen.findByRole('dialog', { name: 'Eliminare questa nota?' });
  expect(writes).toHaveLength(1);
  fireEvent.click(within(dialog).getByRole('button', { name: 'Elimina la nota' }));
  await waitFor(() => {
    expect(within(panel).queryByText('Richiamare Zanetti')).toBeNull();
  });
  expect(writes[1]).toMatchObject({ method: 'DELETE', path: '/api/documents/d2/notes/n2' });
});
