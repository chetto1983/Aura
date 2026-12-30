import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import titles from '../../../internal/agui/testdata/document-titles.json';
import { renderDocuments, urlOf } from './documentsTestServer';
import { titleOf } from './documentsModel';
import {
  button,
  choose,
  detail,
  inbox,
  library,
  onPhone,
  ready,
  title,
  waiting,
} from './openDocumentTest';
import i18n from '@/i18n/i18n';

// The title of an open document is its file's name: changing it renames the file, and the document
// has another address after.

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});
afterEach(() => {
  vi.unstubAllGlobals();
});

const QUESTION = 'Chiudere senza salvare?';
const field = () => screen.getByLabelText<HTMLInputElement>('Titolo');
const type = (text: string) => {
  fireEvent.change(field(), { target: { value: text } });
};
const setDay = (day: string) => {
  fireEvent.change(screen.getByLabelText('Data'), { target: { value: day } });
};
const typeNote = async (text: string) => {
  fireEvent.mouseDown(screen.getByRole('tab', { name: 'Note' }), { button: 0 });
  fireEvent.change(await screen.findByLabelText('Nuova nota'), { target: { value: text } });
};
const showDetails = () => {
  fireEvent.mouseDown(screen.getByRole('tab', { name: 'Dettagli' }), { button: 0 });
};

/** open leads from a list to d2, a scan that waits, with the way on known. */
async function open(from = '/documents/inbox', at = inbox('d2')) {
  const server = waiting();
  const view = renderDocuments(from);
  await screen.findByRole(
    'heading',
    { name: /Da controllare|Tutti|Documenti/ },
    { timeout: 10_000 },
  );
  await act(async () => {
    await view.router.navigate(at);
  });
  await title('fattura_2026_044');
  await screen.findByLabelText('Titolo');
  await ready('Va bene, avanti');
  const sent = () => server.writes.map((w) => `${w.method} ${w.path}`);
  const path = () => view.router.state.location.pathname;
  return { ...view, server, sent, path };
}

it.each(titles)('shows $file as "$title", the ending the server puts back', (name) => {
  expect(titleOf(name.file)).toBe(name.title);
});

describe('the title', () => {
  it('is the first field, and the heading keeps the saved one while another is typed', async () => {
    await open();
    expect(field().value).toBe('fattura_2026_044');
    const correspondent = screen.getByRole('combobox', { name: 'Corrispondente' });
    expect(
      field().compareDocumentPosition(correspondent) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Salva' })).toBeNull();
    type('Fattura marzo');
    expect(button('Salva')).toHaveProperty('disabled', false);
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('fattura_2026_044');
    await choose('Annulla modifiche');
    expect(field().value).toBe('fattura_2026_044');
    expect(screen.queryByRole('button', { name: 'Salva' })).toBeNull();
  });

  it('is saved after the other fields by "Salva", and the address is the new one', async () => {
    const { router, server, sent, path } = await open();
    setDay('2026-04-15');
    type('  Fattura marzo ');
    fireEvent.click(button('Salva'));
    fireEvent.click(button('Salva'));
    await title('Fattura marzo');
    expect(sent()).toEqual(['PATCH /api/documents/d2', 'PUT /api/documents/d2/title']);
    expect(server.writes.at(-1)?.body).toEqual({ title: 'Fattura marzo' });
    expect(path()).toBe('/documents/document/d2-bis');
    expect(router.state.location.search).toContain('inbox=true');
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Salva' })).toBeNull();
    });
    expect(field().value).toBe('Fattura marzo');
    expect(screen.queryByText(/non c’è più/)).toBeNull();
    await ready('Va bene, avanti');
    fireEvent.click(button('Va bene, avanti'));
    await title('ddt_2026_118');
    expect(sent().slice(2)).toEqual(['POST /api/documents/d2-bis/review']);
  });

  it('leaves Back leading to the list', async () => {
    const { router, path } = await open();
    type('Fattura marzo');
    fireEvent.click(button('Salva'));
    await title('Fattura marzo');
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Salva' })).toBeNull();
    });
    await act(async () => {
      await router.navigate(-1);
    });
    expect(path()).toBe('/documents/inbox');
  });

  it('is saved last by "Va bene, avanti", which goes on', async () => {
    const { sent, path } = await open();
    setDay('2026-04-15');
    type('Fattura marzo');
    fireEvent.click(button('Va bene, avanti'));
    fireEvent.click(button('Va bene, avanti'));
    await title('ddt_2026_118');
    expect(path()).toBe('/documents/document/d3');
    expect(sent()).toEqual([
      'PATCH /api/documents/d2',
      'POST /api/documents/d2/review',
      'PUT /api/documents/d2/title',
    ]);
  });

  it('is not sent when only the blanks around it changed', async () => {
    const { sent } = await open();
    type(' fattura_2026_044  ');
    expect(screen.queryByRole('button', { name: 'Salva' })).toBeNull();
    fireEvent.click(button('Va bene, avanti'));
    await title('ddt_2026_118');
    expect(sent()).toEqual(['POST /api/documents/d2/review']);
  });

  it('keeps a note that is not added yet, when saved by "Salva"', async () => {
    await open();
    await typeNote('Richiamare Zanetti');
    showDetails();
    type('Fattura marzo');
    fireEvent.click(button('Salva'));
    await title('Fattura marzo');
    fireEvent.mouseDown(screen.getByRole('tab', { name: 'Note' }), { button: 0 });
    expect(await screen.findByLabelText('Nuova nota')).toHaveProperty(
      'value',
      'Richiamare Zanetti',
    );
  });
});

describe('a title changed twice', () => {
  it('keeps a note that is not added yet through both', async () => {
    const { path } = await open();
    await typeNote('Richiamare Zanetti');
    showDetails();
    for (const [name, at] of [
      ['Fattura marzo', 'd2-bis'],
      ['Fattura aprile', 'd2-bis-bis'],
    ] as const) {
      type(name);
      fireEvent.click(button('Salva'));
      await title(name);
      expect(path()).toBe(`/documents/document/${at}`);
      await waitFor(() => {
        expect(screen.queryByRole('button', { name: 'Salva' })).toBeNull();
      });
    }
    fireEvent.mouseDown(screen.getByRole('tab', { name: 'Note' }), { button: 0 });
    expect(await screen.findByLabelText('Nuova nota')).toHaveProperty(
      'value',
      'Richiamare Zanetti',
    );
  });
});

describe('a title that is refused', () => {
  it.each([
    ['title_empty', '', 'Scrivi un titolo: un documento non può restare senza.'],
    ['title_too_long', 'x'.repeat(201), /^Questo titolo è troppo lungo: al massimo 200 caratteri/],
    [
      'title_characters',
      'a/b',
      'In un titolo non possono esserci / e \\, né caratteri che non si vedono.',
    ],
    ['title_dot', '..', 'Un titolo non può cominciare con un punto.'],
    ['title_taken', 'Fattura', 'Un altro file ha già questo titolo: scegline uno diverso.'],
  ])('says why under the field and keeps what was typed: %s', async (code, typed, why) => {
    const { server, sent, path } = await open();
    server.refuseTitle = code;
    setDay('2026-04-15');
    type(typed);
    fireEvent.click(button('Salva'));
    const reason = await screen.findByText(why);
    expect(reason.id).toBe(field().getAttribute('aria-describedby'));
    expect(field().getAttribute('aria-invalid')).toBe('true');
    expect(field().value).toBe(typed);
    expect(screen.getByText('Il resto è salvato, il titolo no.')).toBeTruthy();
    expect(sent()).toEqual(['PATCH /api/documents/d2', 'PUT /api/documents/d2/title']);
    expect(path()).toBe('/documents/document/d2');
    expect(document.body.textContent).not.toMatch(/title_|HTTP|40\d/);

    server.refuseTitle = undefined;
    type('Fattura marzo');
    expect(screen.queryByText(why)).toBeNull();
    fireEvent.click(button('Salva'));
    await title('Fattura marzo');
  });

  it('stays on the paper after "Va bene, avanti", which is confirmed all the same', async () => {
    const { server, sent, path } = await open();
    server.refuseTitle = 'title_taken';
    server.refuse = (_method, asked) => {
      if (asked.endsWith('/review'))
        server.held.set('d2', { ...detail('d2'), reviewed_at: '2026-10-18T12:00:00Z' });
      return undefined;
    };
    type('Fattura');
    fireEvent.click(button('Va bene, avanti'));
    await screen.findByText('Un altro file ha già questo titolo: scegline uno diverso.');
    expect(sent()).toEqual(['POST /api/documents/d2/review', 'PUT /api/documents/d2/title']);
    expect(path()).toBe('/documents/document/d2');
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Va bene, avanti' })).toBeNull();
    });
    expect(field().value).toBe('Fattura');
    expect(button('Salva')).toHaveProperty('disabled', false);
    await ready('Documento successivo');
  });

  it('takes the new title when a value changed meanwhile, and says to check again', async () => {
    const { server, sent, path } = await open();
    const original = fetch;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (!urlOf(input).endsWith('/review')) return original(input, init);
        server.writes.push({ method: 'POST', path: '/api/documents/d2/review', body: undefined });
        return Promise.resolve(Response.json({ ok: true, confirmed: false }));
      }),
    );
    type('Fattura marzo');
    fireEvent.click(button('Va bene, avanti'));
    await title('Fattura marzo');
    expect(screen.getByText(/Un valore è cambiato mentre guardavi/)).toBeTruthy();
    expect(sent()).toEqual(['POST /api/documents/d2/review', 'PUT /api/documents/d2/title']);
    expect(path()).toBe('/documents/document/d2-bis');
    await ready('Va bene, avanti');
  });

  it('says both that a value changed and that the title may have', async () => {
    const { server } = await open();
    server.refuseTitle = 'title_unsettled';
    const original = fetch;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
        urlOf(input).endsWith('/review')
          ? Promise.resolve(Response.json({ ok: true, confirmed: false }))
          : original(input, init),
      ),
    );
    type('Fattura marzo');
    fireEvent.click(button('Va bene, avanti'));
    expect(await screen.findByText(/Un valore è cambiato.*Non so se il titolo/)).toBeTruthy();
  });

  it('keeps the page when the renamed document cannot be read', async () => {
    const { server, path } = await open();
    server.refuse = (method, asked) =>
      method === 'GET' && asked === '/api/documents/d2-bis' ? 503 : undefined;
    setDay('2026-04-15');
    type('Fattura marzo');
    fireEvent.click(button('Salva'));
    await title('Fattura marzo');
    expect(path()).toBe('/documents/document/d2-bis');
    expect(screen.getByLabelText('Data')).toHaveProperty('value', '2026-04-15');
    expect(await screen.findByText(/la pagina non è riuscita a rileggerla/)).toBeTruthy();
    expect(screen.queryByText(/non c’è più/)).toBeNull();
  });

  it('says in plain words that it did not go, whatever the failure', async () => {
    const { server } = await open();
    server.refuse = (method, path) =>
      method === 'PUT' && path.endsWith('/title') ? 500 : undefined;
    type('Fattura marzo');
    fireEvent.click(button('Salva'));
    await screen.findByText('Non sono riuscita a cambiare il titolo. Riprova.');
    expect(field().value).toBe('Fattura marzo');
    expect(document.body.textContent).not.toMatch(/HTTP|500|refused|Il resto è salvato/);
  });
});

describe('a title that may have changed', () => {
  const LOOK =
    'Non so se il titolo è cambiato. Prima di riprovare, cerca il documento nell’elenco: può avere già il nome nuovo.';

  it('sends the person to the list when the server cannot say', async () => {
    const { server } = await open();
    server.refuseTitle = 'title_unsettled';
    setDay('2026-04-15');
    type('Fattura marzo');
    fireEvent.click(button('Salva'));
    await screen.findByText(LOOK);
    expect(field().value).toBe('Fattura marzo');
    expect(field().getAttribute('aria-invalid')).toBeNull();
    expect(document.body.textContent).not.toMatch(/Riprova|il titolo no|title_/);
  });

  it.each([
    ['the answer is lost', () => Promise.reject(new TypeError('Failed to fetch'))],
    ['a gateway answers for it', () => Promise.resolve(new Response('Bad', { status: 502 }))],
  ])('and when the paper left this address: %s', async (_, answer) => {
    const { server } = await open();
    const original = fetch;
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const res = await original(input, init);
        return init?.method === 'PUT' ? answer() : res;
      }),
    );
    type('Fattura marzo');
    fireEvent.click(button('Salva'));
    await screen.findByText(LOOK);
    await waitFor(() => {
      expect(button('Va bene, avanti')).toHaveProperty('disabled', true);
    });
    expect(document.body.textContent).not.toMatch(/Riprova|non c’è più|HTTP|fetch/);
    fireEvent.click(button('Salva'));
    await waitFor(() => {
      expect(button('Salva')).toHaveProperty('disabled', false);
    });
    expect(screen.getByText(LOOK)).toBeTruthy();
    expect(server.writes.filter((w) => w.method === 'PUT')).toHaveLength(1);
  });
});

describe('the question before what was typed is left', () => {
  const asked = async (name = QUESTION) => {
    const question = await screen.findByRole('dialog', { name });
    return question.querySelector('[data-slot="dialog-description"]')?.textContent;
  };
  const answer = (name: string) => {
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name }));
  };

  it('names all that is lost on the way out, and saves none of it', async () => {
    const { sent, path } = await open();
    await typeNote('Richiamare Zanetti');
    showDetails();
    setDay('2026-04-15');
    type('Fattura marzo');
    fireEvent.click(button('Salta'));
    expect(await asked()).toBe(
      'Se esci ora perdi le modifiche ai campi, il nuovo titolo e la nota che non hai aggiunto.',
    );
    answer('Resta');
    expect(field().value).toBe('Fattura marzo');
    fireEvent.click(button('Salta'));
    await asked();
    answer('Esci senza salvare');
    await title('ddt_2026_118');
    expect(path()).toBe('/documents/document/d3');
    expect(sent()).toEqual([]);
  });

  it('names what "Va bene, avanti" saves and what it does not', async () => {
    const { sent } = await open();
    await typeNote('Richiamare Zanetti');
    showDetails();
    fireEvent.click(button('Va bene, avanti'));
    expect(await asked('Andare avanti lo stesso?')).toBe(
      'Confermo il documento, ma perdi la nota che non hai aggiunto.',
    );
    answer('Resta');
    setDay('2026-04-15');
    type('Fattura marzo');
    fireEvent.click(button('Va bene, avanti'));
    expect(await asked('Andare avanti lo stesso?')).toBe(
      'Salvo le modifiche ai campi e il nuovo titolo e confermo il documento, ma perdi la nota che non hai aggiunto.',
    );
    expect(sent()).toEqual([]);
    answer('Continua');
    await title('ddt_2026_118');
    expect(sent()).toHaveLength(3);
  });

  it('is asked before a new title takes the file away from its open editor', async () => {
    const { sent } = await open();
    await choose('Modifica');
    const frame = await waitFor(() => {
      const found = document.querySelector('iframe');
      if (!found) throw new Error('Missing the editor');
      return found;
    });
    act(() => {
      window.dispatchEvent(
        new MessageEvent('message', {
          origin: location.origin,
          source: frame.contentWindow,
          data: { type: 'pdfcraft:dirty', dirty: true },
        }),
      );
    });
    type('Fattura marzo');
    fireEvent.click(button('Salva'));
    expect(await asked('Salvare lo stesso?')).toBe(
      'Salvo il nuovo titolo, ma perdi le modifiche al file.',
    );
    answer('Resta');
    expect(sent()).toEqual([]);
    fireEvent.click(button('Salva'));
    await asked('Salvare lo stesso?');
    answer('Continua');
    await title('Fattura marzo');
  });

  it('is asked by the phone’s Back', async () => {
    onPhone();
    const { router, path } = await open('/documents/library', library('d2'));
    type('Fattura marzo');
    await act(async () => {
      await router.navigate(-1);
    });
    expect(await asked()).toBe('Se esci ora perdi il nuovo titolo.');
    answer('Resta');
    expect(path()).toBe('/documents/document/d2');
    expect(field().value).toBe('Fattura marzo');
  });
});

it('says in the history that the paper was renamed, without the file’s place', async () => {
  const { server } = await open();
  server.held.set('d3', {
    ...detail('d3'),
    history: [
      {
        field: 'source_key',
        value_key: 'chat/ddt_2026_118.pdf',
        action: 'renamed',
        actor: 'operator',
        at: '2026-10-18T10:00:00Z',
      },
    ],
  });
  fireEvent.click(button('Salta'));
  await title('ddt_2026_118');
  fireEvent.mouseDown(screen.getByRole('tab', { name: 'Storico' }), { button: 0 });
  expect((await screen.findByRole('list', { name: 'Storico' })).textContent).toBe(
    'Rinominato da te · 18 ott 2026',
  );
});

describe('Enter in the title', () => {
  const enter = () => {
    fireEvent.keyDown(field(), { key: 'Enter' });
  };

  it('saves as "Salva" does, once however often pressed', async () => {
    const { sent } = await open();
    type('Fattura marzo');
    enter();
    enter();
    await title('Fattura marzo');
    expect(sent()).toEqual(['PUT /api/documents/d2/title']);
  });

  it('sends nothing when nothing changed, or while a word is composed', async () => {
    const { sent } = await open();
    enter();
    type('Fattura marzo');
    fireEvent.keyDown(field(), { key: 'Enter', isComposing: true });
    expect(sent()).toEqual([]);
  });
});
