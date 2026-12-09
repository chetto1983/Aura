import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CRMFieldSettings } from './CRMFieldSettings';
import type { CRMField } from './settingsApi';
import i18n from '@/i18n/i18n';

const FIELDS: readonly CRMField[] = [
  {
    id: 'em',
    code: 'emails',
    name: 'Email',
    type: 'email',
    active: true,
    system: true,
    currency: null,
  },
  {
    id: 'jt',
    code: 'job_title',
    name: 'Qualifica',
    type: 'text',
    active: true,
    system: false,
    currency: null,
  },
  {
    id: 'fo',
    code: 'fonte',
    name: 'Fonte',
    type: 'text',
    active: false,
    system: false,
    currency: null,
  },
  {
    id: 'fc',
    code: 'fase_cliente',
    name: 'Fase cliente',
    type: 'select',
    active: true,
    system: false,
    currency: null,
  },
  {
    id: 'am',
    code: 'budget',
    name: 'Budget',
    type: 'currency',
    active: true,
    system: false,
    currency: 'EUR',
  },
];

const CURRENCIES = [
  { code: 'EUR', name: 'euro (EUR)' },
  { code: 'USD', name: 'dollaro statunitense (USD)' },
];

const CHOICES = [
  { id: 'nuo', name: 'Nuovo', color: null, records: 2 },
  { id: 'fed', name: 'Fedele', color: null, records: 0 },
];

interface Sent {
  readonly method: string;
  readonly url: string;
  readonly body: unknown;
}

// /api/me and the people's field settings at the fetch boundary. A write answers `write`.
function stubServer(
  admin: boolean,
  write: { status: number; body: unknown },
  stored: { fields: typeof FIELDS } = { fields: FIELDS },
  read: { colors: boolean; encrypted: boolean; options: typeof CHOICES } = {
    colors: false,
    encrypted: false,
    options: CHOICES,
  },
) {
  const sent: Sent[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      const method = init?.method ?? 'GET';
      if (url.endsWith('/api/me'))
        return Promise.resolve(
          new Response(
            JSON.stringify({
              identity_id: 'id-1',
              name: 'operator',
              capabilities: admin ? ['identity.create'] : ['agent.run'],
            }),
          ),
        );
      if (url.endsWith('/options') && method === 'GET')
        return Promise.resolve(new Response(JSON.stringify({ data: read })));
      if (url.includes('/api/crm/settings/fields/people')) {
        sent.push({
          method,
          url,
          body: JSON.parse(typeof init?.body === 'string' ? init.body : 'null') as unknown,
        });
        if (method !== 'GET')
          return Promise.resolve(
            new Response(write.status === 204 ? null : JSON.stringify(write.body), {
              status: write.status,
            }),
          );
        return Promise.resolve(
          new Response(JSON.stringify({ data: { fields: stored.fields, currencies: CURRENCIES } })),
        );
      }
      return Promise.resolve(new Response('{}', { status: 404 }));
    }),
  );
  return sent;
}

async function openFields(
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } }),
) {
  render(
    <QueryClientProvider client={client}>
      <CRMFieldSettings entity="people" />
    </QueryClientProvider>,
  );
  fireEvent.click(await screen.findByRole('button', { name: 'Campi' }));
  await screen.findByRole('textbox', { name: 'Nome del campo Qualifica' });
  return screen.getByRole('dialog');
}

const writes = (sent: readonly Sent[]) => sent.filter((call) => call.method !== 'GET');

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('CRMFieldSettings', () => {
  it('is not offered to a member', async () => {
    const sent = stubServer(false, { status: 200, body: {} });
    render(
      <QueryClientProvider client={new QueryClient()}>
        <CRMFieldSettings entity="people" />
      </QueryClientProvider>,
    );
    await waitFor(() => {
      expect(vi.mocked(fetch)).toHaveBeenCalled();
    });
    expect(screen.queryByRole('button', { name: 'Campi' })).toBeNull();
    expect(sent).toEqual([]);
  });

  it('keeps a system field’s name and visibility, and shows a hidden field as hidden', async () => {
    stubServer(true, { status: 200, body: {} });
    const dialog = await openFields();
    expect(
      within(dialog).getByRole<HTMLInputElement>('textbox', { name: 'Nome del campo Email' })
        .disabled,
    ).toBe(true);
    expect(
      within(dialog).getByRole<HTMLButtonElement>('button', { name: 'Nascondi Email' }).disabled,
    ).toBe(true);
    expect(within(dialog).getByText('nascosto')).toBeTruthy();
    expect(within(dialog).getByRole('button', { name: 'Mostra Fonte' })).toBeTruthy();
  });

  // A system field has no delete and a text field no choices: their rows ran wider names (2026-12-07).
  it('gives every row as many cells, so the names line up', async () => {
    stubServer(true, { status: 200, body: {} });
    const dialog = await openFields();
    const cells = within(dialog)
      .getAllByRole('listitem')
      .map((row) => row.querySelector('form')?.children.length);
    expect(cells.length).toBeGreaterThan(2);
    expect(new Set(cells).size).toBe(1);
  });

  it('renames, hides and shows a field, each change on its own', async () => {
    const sent = stubServer(true, { status: 200, body: { data: FIELDS[1] } });
    const dialog = await openFields();
    const rename = within(dialog).getByRole('button', { name: 'Rinomina Qualifica' });
    expect((rename as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Nome del campo Qualifica' }), {
      target: { value: ' Fonte ' },
    });
    expect(within(dialog).getByText('Un altro campo ha già questo nome.')).toBeTruthy();
    expect((rename as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Nome del campo Qualifica' }), {
      target: { value: ' Ruolo ' },
    });
    fireEvent.click(rename);
    await waitFor(() => {
      expect(writes(sent)).toHaveLength(1);
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Nascondi Qualifica' }));
    await waitFor(() => {
      expect(writes(sent)).toHaveLength(2);
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Mostra Fonte' }));
    await waitFor(() => {
      expect(writes(sent)).toHaveLength(3);
    });
    expect(writes(sent).map(({ method, url, body }) => [method, url, body])).toEqual([
      ['PATCH', '/api/crm/settings/fields/people/jt', { name: 'Ruolo' }],
      ['PATCH', '/api/crm/settings/fields/people/jt', { active: false }],
      ['PATCH', '/api/crm/settings/fields/people/fo', { active: true }],
    ]);
  });

  it("sets an amount field's currency, and offers none on another type", async () => {
    const sent = stubServer(true, { status: 200, body: { data: FIELDS[4] } });
    const dialog = await openFields();
    expect(within(dialog).getAllByRole('combobox', { name: /^Valuta di / })).toHaveLength(1);
    const currency = within(dialog).getByRole('combobox', { name: 'Valuta di Budget' });
    expect(currency.textContent).toBe('EUR');
    fireEvent.click(currency);
    fireEvent.click(await screen.findByRole('option', { name: 'USD' }));
    await waitFor(() => {
      expect(writes(sent)).toHaveLength(1);
    });
    expect(writes(sent).map(({ method, url, body }) => [method, url, body])).toEqual([
      ['PATCH', '/api/crm/settings/fields/people/am', { currency: 'USD' }],
    ]);
  });

  it('adds a choice field with its choices', async () => {
    const sent = stubServer(true, { status: 201, body: { data: FIELDS[1] } });
    const dialog = await openFields();
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Nuovo campo' }), {
      target: { value: 'Canale' },
    });
    fireEvent.click(within(dialog).getByRole('combobox', { name: 'Tipo del nuovo campo' }));
    fireEvent.click(await screen.findByRole('option', { name: 'Scelta' }));
    const add = within(dialog).getByRole('button', { name: 'Aggiungi campo' });
    expect((add as HTMLButtonElement).disabled).toBe(true);
    expect(
      within(dialog).getByText('Un campo a scelta ha bisogno di almeno una scelta.'),
    ).toBeTruthy();
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Scelte, una per riga' }), {
      target: { value: 'Fiera\n Web \n' },
    });
    fireEvent.click(add);
    await waitFor(() => {
      expect(writes(sent)).toHaveLength(1);
    });
    expect(writes(sent)[0]).toEqual({
      method: 'POST',
      url: '/api/crm/settings/fields/people',
      body: { name: 'Canale', type: 'select', options: ['Fiera', 'Web'] },
    });
    await waitFor(() => {
      expect(
        within(dialog).getByRole<HTMLInputElement>('textbox', { name: 'Nuovo campo' }).value,
      ).toBe('');
    });
  });

  it('shows the CRM’s reason when it refuses a new field', async () => {
    stubServer(true, {
      status: 422,
      body: { error: 'crm_refused', message: 'Too many fields.' },
    });
    const dialog = await openFields();
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Nuovo campo' }), {
      target: { value: 'Compleanno' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Aggiungi campo' }));
    expect(
      await within(dialog).findByText('Il CRM ha rifiutato la richiesta: Too many fields.'),
    ).toBeTruthy();
  });

  it('deletes a field after one confirmation, and shows why the CRM refuses one', async () => {
    const stored = { fields: FIELDS };
    const sent = stubServer(true, { status: 204, body: null }, stored);
    const dialog = await openFields();
    expect(within(dialog).queryByRole('button', { name: 'Elimina Email' })).toBeNull();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Elimina Fonte' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Eliminare il campo Fonte?' });
    expect(writes(sent)).toEqual([]);
    stored.fields = FIELDS.filter((field) => field.id !== 'fo');
    fireEvent.click(within(confirm).getByRole('button', { name: 'Elimina' }));
    await waitFor(() => {
      expect(screen.queryByRole('textbox', { name: 'Nome del campo Fonte' })).toBeNull();
    });
    expect(writes(sent).map(({ method, url }) => [method, url])).toEqual([
      ['DELETE', '/api/crm/settings/fields/people/fo'],
    ]);
  });

  it('keeps the confirmation open with the CRM’s reason when it refuses a delete', async () => {
    stubServer(true, {
      status: 422,
      body: {
        error: 'crm_refused',
        message: '"Qualifica" è visibile e alcuni record hanno ancora un valore.',
      },
    });
    const dialog = await openFields();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Elimina Qualifica' }));
    const confirm = await screen.findByRole('alertdialog');
    fireEvent.click(within(confirm).getByRole('button', { name: 'Elimina' }));
    expect(
      await within(confirm).findByText(
        'Il CRM ha rifiutato la richiesta: "Qualifica" è visibile e alcuni record hanno ancora un valore.',
      ),
    ).toBeTruthy();
  });

  it("shows another administrator's rename in a name nobody typed in", async () => {
    const stored = { fields: FIELDS };
    stubServer(true, { status: 200, body: {} }, stored);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const dialog = await openFields(client);
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Nome del campo Fonte' }), {
      target: { value: 'Canale' },
    });
    stored.fields = FIELDS.map((field) =>
      field.id === 'jt' ? { ...field, name: 'Ruolo' } : field,
    );
    await act(() => client.invalidateQueries());
    const renamed = await within(dialog).findByRole<HTMLInputElement>('textbox', {
      name: 'Nome del campo Ruolo',
    });
    expect(renamed.value).toBe('Ruolo');
    expect(within(dialog).getByRole('button', { name: 'Rinomina Ruolo' })).toHaveProperty(
      'disabled',
      true,
    );
    // What was typed stays.
    expect(
      within(dialog).getByRole<HTMLInputElement>('textbox', { name: 'Nome del campo Fonte' }).value,
    ).toBe('Canale');
  });

  it('offers a description for each choice, except on an encrypted field', async () => {
    for (const encrypted of [false, true]) {
      stubServer(true, { status: 200, body: {} }, undefined, {
        colors: false,
        encrypted,
        options: CHOICES,
      });
      const dialog = await openFields();
      fireEvent.click(within(dialog).getByRole('button', { name: 'Scelte di Fase cliente' }));
      const choices = await within(dialog).findByRole('region', {
        name: 'Impostazioni CRM: scelte di Fase cliente',
      });
      await within(choices).findByText('2 record');
      expect(
        within(choices).queryAllByRole('textbox', { name: /^Descrizione di/ }).length,
        `encrypted: ${String(encrypted)}`,
      ).toBe(encrypted ? 0 : 2);
      cleanup();
    }
  });

  it('edits a choice field’s choices in the dialog, then goes back to the fields', async () => {
    const sent = stubServer(true, {
      status: 200,
      body: { data: { colors: false, options: CHOICES } },
    });
    const dialog = await openFields();
    expect(within(dialog).queryByRole('button', { name: 'Scelte di Qualifica' })).toBeNull();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Scelte di Fase cliente' }));
    const choices = await within(dialog).findByRole('region', {
      name: 'Impostazioni CRM: scelte di Fase cliente',
    });
    expect(await within(choices).findByText('2 record')).toBeTruthy();
    // The field does not show colours, so the editor offers none.
    expect(within(choices).queryByRole('button', { name: /^Colore di/ })).toBeNull();
    fireEvent.change(within(choices).getByRole('textbox', { name: 'Nome della scelta 2' }), {
      target: { value: 'Abituale' },
    });
    fireEvent.click(within(choices).getByRole('button', { name: 'Togli Nuovo' }));
    expect(within(choices).getByText('«Nuovo» è in 2 record: spostali in')).toBeTruthy();
    fireEvent.click(
      within(choices).getByRole('combobox', { name: 'Dove vanno i record di Nuovo' }),
    );
    fireEvent.click(await screen.findByRole('option', { name: 'Abituale' }));
    fireEvent.click(within(choices).getByRole('button', { name: 'Salva' }));
    await within(dialog).findByRole('textbox', { name: 'Nome del campo Qualifica' });
    expect(writes(sent)).toEqual([
      {
        method: 'PUT',
        url: '/api/crm/settings/fields/people/fc/options',
        body: {
          options: [{ id: 'fed', name: 'Abituale', was: 'Fedele' }],
          removed: ['nuo'],
          replacements: { nuo: 'fed' },
        },
      },
    ]);
  });
});
