import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DETAILS, PAGE, renderDetail, renderDocuments, stubServer } from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

/** openInvoice opens the invoice that waits for review from the list, by its name. */
async function openInvoice() {
  renderDocuments();
  // The full suite runs 400+ files at once, and the first render of the routed archive then
  // misses the one-second default window (measured 2026-11-29: fails in the suite, passes alone).
  const cold = { timeout: 10_000 };
  fireEvent.click(await screen.findByRole('button', { name: /fattura_2026_044/ }, cold));
  await screen.findByRole('heading', { name: 'fattura_2026_044' }, cold);
}

const DATE = 'Data';
const changeDate = () => {
  fireEvent.change(screen.getByLabelText(DATE), { target: { value: '2026-04-15' } });
};
const save = () => screen.getByRole('button', { name: 'Salva' });

/** openLetter opens the document that holds guesses, once its lists name them. */
async function openLetter() {
  renderDetail('d4');
  await screen.findByRole('button', { name: 'Forse: Contratto' });
}

/** reviewNext presses "Va bene, avanti" once the neighbours let it. */
async function reviewNext() {
  const button = screen.getByRole('button', { name: 'Va bene, avanti' });
  await waitFor(() => {
    expect(button).toHaveProperty('disabled', false);
  });
  fireEvent.click(button);
}

describe('document detail', () => {
  it('stands every unconfirmed value in its field, with no mark and nothing to save', async () => {
    stubServer();
    await openInvoice();
    expect(screen.getByRole('combobox', { name: 'Tipo' }).textContent).toBe('Fattura');
    expect(screen.getByRole('combobox', { name: 'Corrispondente' }).textContent).toBe(
      'Gialli Import',
    );
    expect(screen.getByLabelText(DATE)).toHaveProperty('value', '2026-04-14');
    expect(screen.queryByText(/estrattore|regola|FATTURA|Data emissione|Suggerito/)).toBeNull();
    expect(screen.queryByRole('button', { name: /^Forse:/ })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Salva' })).toBeNull();
  });

  it('offers each guess as one button, and not the one the field already holds', async () => {
    stubServer();
    await openLetter();
    const names = screen.getAllByRole('button', { name: /^Forse:/ }).map((b) => b.textContent);
    expect(names).toEqual([
      'Forse: Verdi SpA',
      'Forse: Contratto',
      'Forse: Lettera',
      'Forse: ricambi',
    ]);
    expect(document.body.textContent).not.toContain('new:');
  });

  it('puts a guess in its field with a tap, without saving it, and the button goes', async () => {
    const { writes } = stubServer();
    await openLetter();
    fireEvent.click(screen.getByRole('button', { name: 'Forse: Contratto' }));
    fireEvent.click(screen.getByRole('button', { name: 'Forse: ricambi' }));
    expect(screen.getByRole('combobox', { name: 'Tipo' }).textContent).toBe('Contratto');
    expect(screen.getByRole('button', { name: 'Togli l’etichetta ricambi' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Forse: Contratto' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Forse: ricambi' })).toBeNull();
    expect(screen.getByRole('button', { name: 'Forse: Lettera' })).toBeTruthy();
    expect(writes).toEqual([]);
    fireEvent.click(save());
    await waitFor(() => {
      expect(writes).toHaveLength(1);
    });
    expect(writes[0]?.body).toEqual({
      set: [
        { field: 'type', value_key: 't-contratto' },
        { field: 'tag', value_key: 'g-ricambi' },
      ],
      remove: [],
    });
  });

  it('saves a new name from a guess as it is, for the server to make a label of', async () => {
    const { writes } = stubServer();
    await openLetter();
    fireEvent.click(screen.getByRole('button', { name: 'Forse: Lettera' }));
    fireEvent.click(screen.getByRole('button', { name: 'Forse: Verdi SpA' }));
    fireEvent.click(save());
    await waitFor(() => {
      expect(writes).toHaveLength(1);
    });
    expect(writes[0]).toEqual({
      method: 'PATCH',
      path: '/api/documents/d4',
      body: {
        set: [
          { field: 'type', value_key: 'new:Lettera' },
          { field: 'counterparty', value_key: 'new:Verdi SpA' },
        ],
        remove: [],
      },
    });
  });

  it('saves only the fields that changed, a value taken off among them', async () => {
    const { writes } = stubServer();
    await openInvoice();
    changeDate();
    fireEvent.click(screen.getByRole('button', { name: 'Togli l’etichetta ricambi' }));
    fireEvent.click(save());
    await waitFor(() => {
      expect(writes).toHaveLength(1);
    });
    expect(writes[0]).toEqual({
      method: 'PATCH',
      path: '/api/documents/d2',
      body: {
        set: [{ field: 'document_date', value_key: '2026-04-15' }],
        remove: [{ field: 'tag', value_key: 'g-ricambi' }],
      },
    });
  });

  it('"Va bene, avanti" on an untouched page sends what it showed and no change', async () => {
    const { writes } = stubServer();
    await openInvoice();
    await reviewNext();
    await waitFor(() => {
      expect(writes.map((w) => `${w.method} ${w.path}`)).toEqual(['POST /api/documents/d2/review']);
    });
    expect(writes[0]?.body).toEqual({
      shown: [
        { field: 'type', value_key: 't-fattura' },
        { field: 'counterparty', value_key: 'c-gialli' },
        { field: 'document_date', value_key: '2026-04-14' },
        { field: 'tag', value_key: 'g-ricambi' },
      ],
    });
  });

  it('"Va bene, avanti" saves a change, then marks reviewed and opens the next result', async () => {
    const { writes } = stubServer();
    const original = fetch;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(
          typeof input === 'string' ? input : input instanceof URL ? input.href : input.url,
          location.origin,
        );
        // The list alone: the strip of papers to check keeps the stub's answer.
        if (url.pathname === '/api/documents' && url.searchParams.get('limit') !== '8')
          return Promise.resolve(
            Response.json({ ...PAGE, rows: [...PAGE.rows, DETAILS.d3], total: 3 }),
          );
        return original(input, init);
      }),
    );
    await openInvoice();
    changeDate();
    await reviewNext();
    expect(await screen.findByRole('heading', { name: 'ddt_2026_118' })).toBeTruthy();
    expect(writes.map((w) => `${w.method} ${w.path}`)).toEqual([
      'PATCH /api/documents/d2',
      'POST /api/documents/d2/review',
    ]);
  });

  it('removes the value the server filled meanwhile into a field the person cleared', async () => {
    const { writes } = stubServer();
    const { client } = renderDetail('d2');
    fireEvent.change(await screen.findByLabelText(DATE), { target: { value: '' } });
    const held = DETAILS.d2;
    if (!held) throw new Error('Missing document fixture');
    void act(() =>
      client.setQueryData(['document', 'documents-test', 'd2'], {
        ...held,
        values: held.values.map((v) => {
          if (v.field === 'document_date') return { ...v, value_key: '2026-04-20' };
          return v.field === 'type' ? { ...v, value_key: 't-contratto' } : v;
        }),
      }),
    );
    // The untouched type shows the fresh value once the row has landed.
    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: 'Tipo' }).textContent).toBe('Contratto');
    });
    expect(screen.getByLabelText(DATE)).toHaveProperty('value', '');
    fireEvent.click(save());
    await waitFor(() => {
      expect(writes).toHaveLength(1);
    });
    expect(writes[0]?.body).toEqual({
      set: [],
      remove: [
        { field: 'document_date', value_key: '2026-04-20' },
        // The one the person saw is refused too, though the document holds it no more.
        {
          field: 'document_date',
          value_key: DETAILS.d2?.values.find((v) => v.field === 'document_date')?.value_key,
        },
      ],
    });
  });

  it('asks before closing with unsaved changes, and closes at once without them', async () => {
    stubServer();
    await openInvoice();
    changeDate();
    fireEvent.click(screen.getByRole('button', { name: /^Tutti/ }));
    let ask = await screen.findByRole('dialog', { name: 'Chiudere senza salvare?' });
    fireEvent.click(within(ask).getByRole('button', { name: 'Resta' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(screen.getByRole('heading', { name: 'fattura_2026_044' })).toBeTruthy();
    fireEvent.keyDown(screen.getByRole('button', { name: 'Altro' }), { key: 'Enter' });
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Annulla modifiche' }));
    fireEvent.click(screen.getByRole('button', { name: /^Tutti/ }));
    fireEvent.click(await screen.findByRole('button', { name: /fattura_2026_044/ }));
    await screen.findByRole('heading', { name: 'fattura_2026_044' });
    changeDate();
    fireEvent.click(screen.getByRole('button', { name: /^Tutti/ }));
    ask = await screen.findByRole('dialog', { name: 'Chiudere senza salvare?' });
    fireEvent.click(within(ask).getByRole('button', { name: 'Esci senza salvare' }));
    expect(await screen.findByRole('button', { name: /fattura_2026_031/ })).toBeTruthy();
  });

  it('offers the original file over its paper', async () => {
    stubServer();
    renderDetail('d2');
    const link = await screen.findByRole('link', { name: 'Scarica' });
    expect(link.getAttribute('download')).toBe('fattura_2026_044.pdf');
    expect(link.getAttribute('href')).toContain('download=true');
  });

  it('lists the history, and says when the operator has not reviewed it yet', async () => {
    stubServer();
    renderDetail('d2');
    fireEvent.mouseDown(await screen.findByRole('tab', { name: 'Storico' }), {
      button: 0,
      ctrlKey: false,
    });
    const history = await screen.findByRole('list', { name: 'Storico' });
    const lines = within(history)
      .getAllByRole('listitem')
      .map((item) => item.textContent);
    expect(lines[0]).toContain('Tipo: Fattura');
    expect(lines[0]).toContain('messo da una regola');
    expect(lines[1]).toContain('Etichetta: ricambi');
    expect(lines[1]).toContain('messa da te');
    expect(screen.getByText('Non ancora rivisto da te')).toBeTruthy();
  });

  it('says Aura recognised what the classifier, the extractor or the chat model set', async () => {
    stubServer();
    renderDetail('d4');
    fireEvent.mouseDown(await screen.findByRole('tab', { name: 'Storico' }), {
      button: 0,
      ctrlKey: false,
    });
    const history = await screen.findByRole('list', { name: 'Storico' });
    const lines = within(history)
      .getAllByRole('listitem')
      .map((item) => item.textContent);
    expect(lines[0]).toContain('Data: 2 mag 2026, riconosciuta da Aura');
    expect(lines[1]).toContain('Etichetta: ricambi, riconosciuta da Aura');
    expect(lines.join()).not.toMatch(/mess[oa]/);
    expect(lines[2]).toContain('tolta da Aura');
    expect(lines[3]).toContain('Tipo: Contratto, riconosciuto da Aura');
  });
});
