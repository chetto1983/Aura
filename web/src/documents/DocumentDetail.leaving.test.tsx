import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { renderDocuments, urlOf } from './documentsTestServer';
import { button, choose, inbox, onPhone, ready, title, waiting } from './openDocumentTest';
import i18n from '@/i18n/i18n';

// What stands between a person and the next paper: a note not added yet, and a press that was
// meant for the paper before.

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});
afterEach(() => {
  vi.unstubAllGlobals();
});

const QUESTION = 'Chiudere senza salvare?';
const pause = (ms: number) => act(() => new Promise((done) => setTimeout(done, ms)));

async function openInvoice() {
  const server = waiting();
  const view = renderDocuments('/documents/inbox');
  await screen.findByRole('heading', { name: 'Da controllare' }, { timeout: 10_000 });
  await act(async () => {
    await view.router.navigate(inbox('d2'));
  });
  await title('fattura_2026_044');
  await ready('Salta');
  return { ...view, writes: server.writes };
}

async function typeNote(text: string, phone: boolean) {
  if (phone) await choose('Note');
  else fireEvent.mouseDown(screen.getByRole('tab', { name: 'Note' }), { button: 0 });
  fireEvent.change(await screen.findByLabelText('Nuova nota'), { target: { value: text } });
  if (!phone) {
    fireEvent.mouseDown(screen.getByRole('tab', { name: 'Dettagli' }), { button: 0 });
    return;
  }
  // The sheet is closed to look at the paper.
  fireEvent.keyDown(document, { key: 'Escape' });
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).toBeNull();
  });
}

describe.each([
  ['a computer', false],
  ['a phone, its sheet closed', true],
])('a note typed and not added, on %s', (_, phone) => {
  beforeEach(() => {
    if (phone) onPhone();
  });

  it.each([
    ['"Va bene, avanti"', 'Va bene, avanti', 'Andare avanti lo stesso?', 'Continua'],
    ['"Salta"', 'Salta', QUESTION, 'Esci senza salvare'],
    ['the way back', /^Da controllare/, QUESTION, 'Esci senza salvare'],
    ['Back', null, QUESTION, 'Esci senza salvare'],
  ])('is asked about before %s leaves it', async (_name, name, asked, yes) => {
    const { router, writes } = await openInvoice();
    await typeNote('Richiamare Zanetti', phone);
    const leave = async () => {
      if (name !== null) fireEvent.click(button(name));
      else
        await act(async () => {
          await router.navigate(-1);
        });
    };
    await leave();
    let question = await screen.findByRole('dialog', { name: asked });
    expect(within(question).getByText(/perdi la nota che non hai aggiunto\.$/)).toBeTruthy();
    fireEvent.click(within(question).getByRole('button', { name: 'Resta' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: asked })).toBeNull();
    });
    expect(router.state.location.pathname).toBe('/documents/document/d2');
    expect(writes).toEqual([]);
    if (phone) await choose('Note');
    else fireEvent.mouseDown(screen.getByRole('tab', { name: 'Note' }), { button: 0 });
    expect(await screen.findByLabelText('Nuova nota')).toHaveProperty(
      'value',
      'Richiamare Zanetti',
    );
    if (phone) {
      fireEvent.keyDown(document, { key: 'Escape' });
      await waitFor(() => {
        expect(screen.queryByRole('dialog')).toBeNull();
      });
    }
    await leave();
    question = await screen.findByRole('dialog', { name: asked });
    fireEvent.click(within(question).getByRole('button', { name: yes }));
    await waitFor(() => {
      expect(router.state.location.pathname).not.toBe('/documents/document/d2');
    });
  });

  it('is not asked about when it is blank', async () => {
    const { router } = await openInvoice();
    await typeNote('  ', phone);
    fireEvent.click(button('Salta'));
    await title('ddt_2026_118');
    expect(router.state.location.pathname).toBe('/documents/document/d3');
  });
});

it('asks nothing about a note that was added', async () => {
  await openInvoice();
  fireEvent.mouseDown(screen.getByRole('tab', { name: 'Note' }), { button: 0 });
  const box = await screen.findByLabelText('Nuova nota');
  fireEvent.change(box, { target: { value: 'Richiamare' } });
  fireEvent.click(button('Aggiungi nota'));
  await waitFor(() => {
    expect(box).toHaveProperty('value', '');
  });
  fireEvent.click(button('Salta'));
  await title('ddt_2026_118');
});

it('counts the pause before a new press from when the next paper is on the page', async () => {
  const { writes } = await openInvoice();
  const original = fetch;
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      if (urlOf(input).endsWith('/d2/review')) await new Promise((done) => setTimeout(done, 700));
      return original(input, init);
    }),
  );
  await ready('Va bene, avanti');
  fireEvent.click(button('Va bene, avanti'));
  await title('ddt_2026_118');
  await ready('Va bene, avanti');
  fireEvent.click(button('Va bene, avanti'));
  await pause(50);
  expect(writes.map((w) => w.path)).toEqual(['/api/documents/d2/review']);
  await pause(650);
  fireEvent.click(button('Va bene, avanti'));
  await title('lettera_2026_007');
  expect(writes.map((w) => w.path)).toEqual([
    '/api/documents/d2/review',
    '/api/documents/d3/review',
  ]);
});
