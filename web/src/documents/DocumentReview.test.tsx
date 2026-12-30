import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { FieldValue } from './documentsApi';
import { DETAILS, renderDetail, stubServer, urlOf } from './documentsTestServer';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});
afterEach(() => {
  vi.unstubAllGlobals();
});

const DATE = 'Data';

/** The invoice as the server holds it: a test changes its values and its answers to the two writes. */
function invoiceServer() {
  const { writes } = stubServer();
  const original = fetch;
  const held = DETAILS.d2;
  if (!held) throw new Error('Missing document fixture');
  const server = {
    writes,
    values: held.values,
    down: false,
    patch: () => Response.json({ ok: true }),
    review: () => Response.json({ ok: true, confirmed: true }),
    set(field: string, key: string, setBy = 'classifier') {
      const value: FieldValue = {
        field,
        value_key: key,
        set_by: setBy,
        accepted: false,
        set_at: '2026-10-18T10:00:00Z',
      };
      server.values = [...server.values.filter((v) => v.field !== field), value];
    },
  };
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(urlOf(input), location.origin).pathname;
      if (path === '/api/documents/d2' && (init?.method ?? 'GET') === 'GET')
        return server.down ? refused() : Response.json({ ...held, values: server.values });
      const answer = await original(input, init);
      if (init?.method === 'PATCH') return server.patch();
      return path.endsWith('/review') ? server.review() : answer;
    }),
  );
  return server;
}

const refused = () => Response.json({ error: 'unavailable' }, { status: 503 });

async function open() {
  const page = renderDetail('d2');
  await screen.findByLabelText(DATE);
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Va bene, avanti' })).toHaveProperty(
      'disabled',
      false,
    );
  });
  return page;
}
const reviewNext = () => {
  fireEvent.click(screen.getByRole('button', { name: 'Va bene, avanti' }));
};
const typeDate = (value: string) => {
  fireEvent.change(screen.getByLabelText(DATE), { target: { value } });
};
const paths = (writes: readonly { method: string; path: string }[]) =>
  writes.map((w) => `${w.method} ${w.path}`);

describe('the review of what the person saw', () => {
  it('sends the values as they stand after the change', async () => {
    const server = invoiceServer();
    await open();
    typeDate('');
    fireEvent.click(screen.getByRole('button', { name: 'Togli l’etichetta ricambi' }));
    reviewNext();
    await waitFor(() => {
      expect(server.writes).toHaveLength(2);
    });
    expect(server.writes[1]?.body).toEqual({
      shown: [
        { field: 'type', value_key: 't-fattura' },
        { field: 'counterparty', value_key: 'c-gialli' },
      ],
    });
  });

  it('stays on a document where a value changed meanwhile, and shows the new one', async () => {
    const server = invoiceServer();
    server.review = () => {
      server.set('type', 't-contratto');
      return Response.json({ ok: true, confirmed: false });
    };
    await open();
    reviewNext();
    await screen.findByText('Un valore è cambiato mentre guardavi: ricontrolla, poi conferma.');
    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: 'Tipo' }).textContent).toBe('Contratto');
      expect(screen.getByRole('button', { name: 'Va bene, avanti' })).toHaveProperty(
        'disabled',
        false,
      );
    });
    server.review = () => Response.json({ ok: true, confirmed: true });
    reviewNext();
    await waitFor(() => {
      expect(server.writes).toHaveLength(2);
    });
    expect(server.writes[1]?.body).toMatchObject({
      shown: expect.arrayContaining([{ field: 'type', value_key: 't-contratto' }]) as unknown,
    });
  });

  it('says that the change is saved when only the confirmation fails', async () => {
    const server = invoiceServer();
    server.patch = () => {
      server.set('document_date', '2026-04-15', 'operator');
      return Response.json({ ok: true });
    };
    server.review = refused;
    await open();
    typeDate('2026-04-15');
    reviewNext();
    await screen.findByText(/La modifica è salvata, la conferma no/);
    expect(screen.getByLabelText(DATE)).toHaveProperty('value', '2026-04-15');
    expect(screen.queryByRole('button', { name: 'Salva' })).toBeNull();
    expect(paths(server.writes)).toEqual([
      'PATCH /api/documents/d2',
      'POST /api/documents/d2/review',
    ]);
  });

  it('keeps the saved value on the page when the document cannot be read again', async () => {
    const server = invoiceServer();
    server.review = () => {
      server.down = true;
      return refused();
    };
    await open();
    typeDate('2026-04-15');
    reviewNext();
    await screen.findByText(/La modifica è salvata, la conferma no/);
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Va bene, avanti' })).toHaveProperty(
        'disabled',
        false,
      );
    });
    expect(screen.getByLabelText(DATE)).toHaveProperty('value', '2026-04-15');
  });

  it('says that a plain save is saved when the document cannot be read again', async () => {
    const server = invoiceServer();
    server.patch = () => {
      server.down = true;
      return Response.json({ ok: true });
    };
    const { onClose } = await open();
    typeDate('2026-04-15');
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await screen.findByText('La modifica è salvata, ma la pagina non è riuscita a rileggerla.');
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Salva' })).toBeNull();
    });
    expect(screen.getByLabelText(DATE)).toHaveProperty('value', '2026-04-15');
    fireEvent.click(screen.getByRole('button', { name: /^Tutti/ }));
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(onClose).toHaveBeenCalled();
  });

  it('sends what was cleared also when Aura has withdrawn it meanwhile', async () => {
    const server = invoiceServer();
    const { client } = await open();
    const seen = server.values.find((v) => v.field === 'document_date')?.value_key;
    typeDate('');
    server.values = server.values.filter((v) => v.field !== 'document_date');
    await act(() => client.invalidateQueries({ queryKey: ['document'] }));
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(server.writes).toHaveLength(1);
    });
    expect(server.writes[0]?.body).toEqual({
      set: [],
      remove: [{ field: 'document_date', value_key: seen }],
    });
  });

  it('confirms nothing when the change fails, and keeps it on the page', async () => {
    const server = invoiceServer();
    server.patch = refused;
    await open();
    typeDate('2026-04-15');
    reviewNext();
    await screen.findByText(/La modifica non è andata a buon fine/);
    expect(paths(server.writes)).toEqual(['PATCH /api/documents/d2']);
    expect(screen.getByLabelText(DATE)).toHaveProperty('value', '2026-04-15');
  });

  it('keeps what the person is typing while Aura looks at the document again', async () => {
    const server = invoiceServer();
    const { client } = await open();
    typeDate('2026-04-15');
    server.set('type', 't-contratto');
    server.set('document_date', '2026-04-20', 'extractor');
    server.values = server.values.filter((v) => v.field !== 'counterparty');
    await act(() => client.invalidateQueries({ queryKey: ['document'] }));
    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: 'Tipo' }).textContent).toBe('Contratto');
    });
    expect(screen.getByRole('combobox', { name: 'Corrispondente' }).textContent).toContain(
      'non assegnato',
    );
    expect(screen.getByLabelText(DATE)).toHaveProperty('value', '2026-04-15');
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(server.writes[0]?.body).toEqual({
        set: [{ field: 'document_date', value_key: '2026-04-15' }],
        remove: [],
      });
    });
  });
});

describe('a name picked with the keyboard', () => {
  /** pick types text in the field's search, presses Enter, and returns the rows there were. */
  const pick = async (text: string) => {
    fireEvent.click(await screen.findByRole('combobox', { name: 'Corrispondente' }));
    const search = await screen.findByRole('combobox', { name: 'Cerca o crea un corrispondente…' });
    if (text !== '') fireEvent.change(search, { target: { value: text } });
    const rows = within(screen.getByRole('listbox', { name: 'Corrispondente' }))
      .getAllByRole('option')
      .map((row) => row.textContent);
    fireEvent.keyDown(search, { key: 'Enter' });
    return rows;
  };

  it('takes the first match, and never "non assegnato"', async () => {
    const server = invoiceServer();
    await open();
    expect(await pick('rossi')).toEqual(['Rossi SRL', 'Crea “rossi”']);
    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: 'Corrispondente' }).textContent).toBe(
        'Rossi SRL',
      );
    });
    expect(server.writes).toHaveLength(0);
  });

  it('creates the name nobody has', async () => {
    const server = invoiceServer();
    await open();
    expect(await pick('Verdi SpA')).toEqual(['Crea “Verdi SpA”']);
    await waitFor(() => {
      expect(server.writes[0]).toMatchObject({
        path: '/api/documents/labels',
        body: { kind: 'counterparty', name: 'Verdi SpA' },
      });
    });
  });

  it('clears the correspondent when "non assegnato" is chosen', async () => {
    const server = invoiceServer();
    await open();
    fireEvent.click(screen.getByRole('combobox', { name: 'Corrispondente' }));
    fireEvent.click(await screen.findByRole('option', { name: '— non assegnato —' }));
    fireEvent.click(screen.getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(server.writes[0]?.body).toMatchObject({
        set: [],
        remove: [{ field: 'counterparty' }],
      });
    });
  });

  it('keeps what the field holds when nothing is typed', async () => {
    invoiceServer();
    await open();
    expect((await pick(''))[0]).toBe('— non assegnato —');
    await waitFor(() => {
      expect(screen.queryByRole('option')).toBeNull();
    });
    expect(screen.getByRole('combobox', { name: 'Corrispondente' }).textContent).toBe(
      'Gialli Import',
    );
  });
});
