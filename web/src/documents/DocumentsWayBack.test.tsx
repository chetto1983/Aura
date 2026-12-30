import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { renderDocuments } from './documentsTestServer';
import { button, ready, title, waiting } from './openDocumentTest';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});
afterEach(() => {
  vi.unstubAllGlobals();
});

/** fromList opens d2 by its card, from a list reached from the trash. */
async function fromList() {
  waiting();
  const view = renderDocuments('/documents/trash');
  await act(async () => {
    await view.router.navigate('/documents/library');
  });
  // Its card in the list, below the one in the strip over it.
  await waitFor(() => {
    expect(screen.getAllByText('fattura_2026_044', { selector: '[data-title]' })).toHaveLength(2);
  });
  fireEvent.click(
    screen.getAllByText('fattura_2026_044', { selector: '[data-title]' })[1] as Element,
  );
  await title('fattura_2026_044');
  const at = () => view.router.state.location.pathname;
  const back = () => act(() => view.router.navigate(-1));
  return { ...view, at, back };
}

describe('the way back from a paper', () => {
  it('is the step behind it, so that Back does not open the paper again', async () => {
    const { at, back } = await fromList();
    fireEvent.click(button(/^Tutti/));
    await waitFor(() => {
      expect(at()).toBe('/documents/library');
    });
    await back();
    expect(at()).toBe('/documents/trash');
  });

  it('asks once about what is not saved, and then leaves', async () => {
    const { at } = await fromList();
    await ready('Va bene, avanti');
    fireEvent.change(screen.getByLabelText('Titolo'), { target: { value: 'Altro' } });
    fireEvent.click(button(/^Tutti/));
    fireEvent.click(await screen.findByRole('button', { name: 'Esci senza salvare' }));
    await waitFor(() => {
      expect(at()).toBe('/documents/library');
    });
    expect(screen.queryByText('Chiudere senza salvare?')).toBeNull();
  });
});

it('one Back leaves a search, however many letters it took', async () => {
  waiting();
  const view = renderDocuments('/documents/library');
  const box = await screen.findByLabelText('Cerca nel titolo e nel testo');
  for (const text of ['b', 'bo', 'bol', 'boll']) fireEvent.change(box, { target: { value: text } });
  await waitFor(() => {
    expect(view.router.state.location.search).toContain('q=boll');
  });
  await act(() => view.router.navigate(-1));
  expect(view.router.state.location.search).not.toContain('q=');
});

it('adds no step for emptying the search', async () => {
  waiting();
  const view = renderDocuments('/documents/library');
  const box = await screen.findByLabelText('Cerca nel titolo e nel testo');
  for (const text of ['b', 'bo', '']) fireEvent.change(box, { target: { value: text } });
  await waitFor(() => {
    expect(view.router.state.location.search).not.toContain('q=');
  });
  await act(() => view.router.navigate(-1));
  expect(view.router.state.location.search).not.toContain('q=');
});
