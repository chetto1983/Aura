import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import CRMWorkspace from './CRMWorkspace';
import i18n from '@/i18n/i18n';

// Tiptap needs a DOM jsdom only half-supports, and these tests are about what the panel sends:
// the rich text surface is a textarea that speaks the same props (as in SkillEditor.test.tsx).
vi.mock('@/components/RichTextEditor', () => ({
  RichTextEditor: ({
    value,
    onChange,
    label,
    readOnly,
  }: {
    value: string;
    onChange: (html: string) => void;
    label: string;
    readOnly?: boolean;
  }) =>
    readOnly === true ? (
      <div>{value}</div>
    ) : (
      <textarea
        aria-label={label}
        defaultValue={value}
        onChange={(event) => {
          onChange(event.target.value);
        }}
      />
    ),
}));

// CRMWorkspace mounts the real SVAR Grid and Kanban against a stubbed /api/crm. What it pins is
// what the surface adds: the search reaches the server, a record opens beside the list and the
// pipeline, the stages are the schema's, and a failure reads as one, never as an empty CRM.

const STAGES = [
  { id: 'pro', label: 'Prospezione' },
  { id: 'neg', label: 'Negoziazione/Revisione' },
];

const PEOPLE = [
  {
    id: 'p-1',
    attributes: {
      name: 'Marco Ferraris',
      company_id: 'c-1',
      created_at: '2026-12-05T14:26:22.000000Z',
      updated_at: '2026-12-05T14:26:22.000000Z',
      custom_fields: {
        job_title: 'Amministratore delegato',
        emails: [{ id: 'm@f.it', label: 'm@f.it' }],
      },
    },
    company: { id: 'c-1', name: 'Officine Meccaniche Ferraris' },
  },
];

const COMPANY = {
  id: 'c-1',
  attributes: {
    name: 'Officine Meccaniche Ferraris',
    created_at: '2026-12-05T14:26:08.000000Z',
    updated_at: '2026-12-05T14:26:08.000000Z',
    custom_fields: { domains: [{ id: 'ferraris-om.it', label: 'ferraris-om.it' }], icp: true },
    people_count: 1,
  },
  people: [{ id: 'p-1', name: 'Marco Ferraris' }],
  creator: { id: 'u-1', name: 'operator@aura.test' },
};

const OTHER_COMPANY = {
  id: 'c-2',
  attributes: { ...COMPANY.attributes, name: 'Cantine Dal Molin', custom_fields: {} },
};

const DEALS = [
  {
    id: 'd-1',
    attributes: {
      name: 'Linea di saldatura robotizzata',
      created_at: '2026-12-05T14:26:36.000000Z',
      updated_at: '2026-12-05T14:26:36.000000Z',
      custom_fields: {
        amount: 185000,
        close_date: '2026-12-22T00:00:00.000000Z',
        stage: STAGES[1],
      },
    },
    company: { id: 'c-1', name: 'Officine Meccaniche Ferraris' },
    contact: { id: 'p-1', name: 'Marco Ferraris' },
  },
];

const NOTE = {
  id: 'n-1',
  attributes: {
    title: 'Chiamata con Marco',
    created_at: '2026-12-05T20:09:53.000000Z',
    updated_at: '2026-12-05T20:09:53.000000Z',
    custom_fields: { body: '<p>Vuole il preventivo</p>' },
  },
};

const TASK = {
  id: 't-1',
  attributes: {
    title: 'Richiamare Marco',
    created_at: '2026-12-05T20:09:53.000000Z',
    updated_at: '2026-12-05T20:09:53.000000Z',
    custom_fields: {
      description: null,
      due_date: '2026-12-11T00:00:00.000000Z',
      priority: { id: 'high', label: 'Alta' },
      status: { id: 'todo', label: 'Da fare' },
    },
  },
};

const SCHEMAS: Record<string, unknown> = {
  notes: { custom_fields: { body: { name: 'Testo', type: 'rich-editor' } } },
  tasks: {
    custom_fields: {
      due_date: { name: 'Scadenza', type: 'date-time' },
      status: {
        name: 'Stato',
        type: 'select',
        options: [
          { id: 'todo', label: 'Da fare' },
          { id: 'done', label: 'Completata' },
        ],
      },
    },
  },
  people: {
    custom_fields: {
      job_title: { name: 'Qualifica', type: 'text' },
      emails: { name: 'Email', type: 'email' },
    },
  },
  companies: {
    custom_fields: {
      domains: { name: 'Domini', type: 'domain' },
      icp: { name: 'ICP', type: 'toggle' },
    },
  },
  opportunities: {
    custom_fields: {
      amount: { name: 'Importo', type: 'currency' },
      close_date: { name: 'Data di chiusura', type: 'date' },
      stage: { name: 'Fase', type: 'select', options: STAGES },
    },
  },
};

function page(items: readonly unknown[]) {
  return { items, page: 1, per_page: 25, total: items.length, has_more: false };
}

interface Sent {
  readonly method: string;
  readonly url: string;
  readonly body: unknown;
}

function stubCRM(opts: { readonly listStatus?: number; readonly writeStatus?: number } = {}) {
  const urls: string[] = [];
  const sent: Sent[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      urls.push(url);
      const path = url.split('?')[0] ?? '';
      const json = (body: unknown, status = 200) =>
        Promise.resolve(new Response(JSON.stringify(body), { status }));
      const method = init?.method ?? 'GET';
      if (method !== 'GET') {
        sent.push({
          method,
          url,
          body: JSON.parse(typeof init?.body === 'string' ? init.body : 'null') as unknown,
        });
        if (opts.writeStatus !== undefined)
          return json(
            { error: 'crm_refused', message: 'Il campo nome è obbligatorio.' },
            opts.writeStatus,
          );
        return json({ data: method === 'POST' ? { ...PEOPLE[0], id: 'p-new' } : PEOPLE[0] });
      }
      const schema = /\/api\/crm\/schema\/(\w+)$/.exec(path);
      if (schema) return json(SCHEMAS[schema[1] ?? '']);
      if (path === '/api/crm/people/p-1' || path === '/api/crm/people/p-new')
        return json({ data: PEOPLE[0] });
      if (path === '/api/crm/companies/c-1') return json({ data: COMPANY });
      if (path === '/api/crm/opportunities/d-1') return json({ data: DEALS[0] });
      if (path === '/api/crm/pipeline')
        return json({
          rows: [{ label: 'Negoziazione/Revisione', count: 4, total_amount: 500000 }],
        });
      if (opts.listStatus !== undefined) return json({ error: 'crm_unavailable' }, opts.listStatus);
      if (path === '/api/crm/people') return json(page(url.includes('q=Nessuno') ? [] : PEOPLE));
      if (path === '/api/crm/opportunities') return json(page(DEALS));
      if (path === '/api/crm/companies') return json(page([COMPANY, OTHER_COMPANY]));
      if (path === '/api/crm/notes') return json(page([NOTE]));
      if (path === '/api/crm/tasks') return json(page([TASK]));
      return json(page([]));
    }),
  );
  return { urls, sent };
}

function renderCRM() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <CRMWorkspace />
    </QueryClientProvider>,
  );
}

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('CRMWorkspace', () => {
  it('lists the contacts with their company, and opens one beside the list', async () => {
    stubCRM();
    renderCRM();
    const cell = await screen.findByText('Marco Ferraris');
    expect(
      screen.getByText('Amministratore delegato presso Officine Meccaniche Ferraris'),
    ).toBeTruthy();
    expect(screen.getByText('1 record')).toBeTruthy();
    fireEvent.click(cell);
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    expect(await within(panel).findByText('Amministratore delegato')).toBeTruthy();
    expect(within(panel).getByText('Qualifica')).toBeTruthy();
    fireEvent.click(within(panel).getByRole('button', { name: 'Chiudi' }));
    expect(screen.queryByRole('complementary', { name: 'Marco Ferraris' })).toBeNull();
  });

  it('sends the search to the server and says when nothing matches', async () => {
    const { urls } = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.change(screen.getByPlaceholderText('Cerca per nome'), {
      target: { value: 'Nessuno' },
    });
    expect(await screen.findByText('Nessun record corrisponde a "Nessuno".')).toBeTruthy();
    expect(urls.some((url) => url.includes('q=Nessuno'))).toBe(true);
  });

  it('shows the deals by the schema stages, each with the count and total the CRM gives', async () => {
    stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    expect(await screen.findByText('Linea di saldatura robotizzata')).toBeTruthy();
    expect(screen.getByText('Prospezione')).toBeTruthy();
    // One deal is loaded; Relaticle counts four in the stage.
    expect(await screen.findByText('4 trattative · 500.000')).toBeTruthy();
    fireEvent.click(screen.getByText('Linea di saldatura robotizzata'));
    const panel = await screen.findByRole('complementary', {
      name: 'Linea di saldatura robotizzata',
    });
    expect(await within(panel).findByText('Negoziazione/Revisione')).toBeTruthy();
    expect(within(panel).getByText('185.000')).toBeTruthy();
  });

  it('switches the deals to a list', async () => {
    stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    await screen.findByText('Linea di saldatura robotizzata');
    fireEvent.click(screen.getByRole('radio', { name: 'Elenco' }));
    expect(await screen.findByText('Fase')).toBeTruthy();
    expect(screen.getByPlaceholderText('Cerca per nome')).toBeTruthy();
  });

  it('says the CRM is missing instead of showing an empty one', async () => {
    stubCRM({ listStatus: 503 });
    renderCRM();
    expect(await screen.findByRole('alert')).toHaveProperty(
      'textContent',
      'Il CRM del team non è installato o non è avviato.',
    );
    await waitFor(() => {
      expect(screen.queryByText('Ancora nessun record.')).toBeNull();
    });
  });

  it('edits a field in place and sends only that field', async () => {
    const { sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Modifica' }));
    fireEvent.change(within(panel).getByLabelText('Qualifica'), { target: { value: 'CFO' } });
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent).toEqual([
        {
          method: 'PATCH',
          url: '/api/crm/people/p-1',
          body: { custom_fields: { job_title: 'CFO' } },
        },
      ]);
    });
    expect(await within(panel).findByRole('button', { name: 'Modifica' })).toBeTruthy();
  });

  it('creates a contact from the toolbar and opens it', async () => {
    const { sent } = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Nuovo contatto' }));
    const form = await screen.findByRole('form', { name: 'Nuovo contatto' });
    const save = within(form).getByRole('button', { name: 'Salva' });
    expect(save).toHaveProperty('disabled', true);
    fireEvent.change(within(form).getByLabelText('Nome'), { target: { value: ' Laura Bianchi ' } });
    fireEvent.change(within(form).getByLabelText('Email'), { target: { value: 'l@b.it' } });
    fireEvent.click(save);
    await waitFor(() => {
      expect(sent[0]).toEqual({
        method: 'POST',
        url: '/api/crm/people',
        body: { name: 'Laura Bianchi', custom_fields: { emails: ['l@b.it'] } },
      });
    });
    expect(await screen.findByRole('complementary', { name: 'Marco Ferraris' })).toBeTruthy();
  });

  it("shows the CRM's own refusal of a save and keeps the form", async () => {
    stubCRM({ writeStatus: 422 });
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Nuovo contatto' }));
    const form = await screen.findByRole('form', { name: 'Nuovo contatto' });
    fireEvent.change(within(form).getByLabelText('Nome'), { target: { value: 'x' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Salva' }));
    expect(await within(form).findByRole('alert')).toHaveProperty(
      'textContent',
      'Il CRM ha rifiutato la richiesta: Il campo nome è obbligatorio.',
    );
    fireEvent.click(within(form).getByRole('button', { name: 'Annulla' }));
    expect(screen.queryByRole('form')).toBeNull();
  });

  it('filters by last activity and by a yes/no field, and takes the filters off', async () => {
    const { urls } = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Oggi' }));
    await waitFor(() => {
      expect(urls.at(-1)).toContain(`filter=${encodeURIComponent('{"updated_at":{"$gte":')}`);
    });
    fireEvent.click(screen.getByRole('button', { name: 'Aziende' }));
    fireEvent.click(await screen.findByRole('button', { name: 'ICP' }));
    await waitFor(() => {
      expect(urls.at(-1)).toContain(
        `filter=${encodeURIComponent('{"custom_fields":{"icp":{"$eq":true}}}')}`,
      );
    });
    expect(urls.at(-1)).toContain('sort=name');
    fireEvent.click(screen.getByRole('button', { name: 'Togli i filtri' }));
    await waitFor(() => {
      expect(urls.at(-1)).not.toContain('filter=');
    });
  });

  it("opens a person's company from the person, and the person back from the company", async () => {
    stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const person = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(
      await within(person).findByRole('button', { name: 'Officine Meccaniche Ferraris' }),
    );
    const company = await screen.findByRole('complementary', {
      name: 'Officine Meccaniche Ferraris',
    });
    expect(await within(company).findByRole('link', { name: 'ferraris-om.it' })).toHaveProperty(
      'href',
      'https://ferraris-om.it/',
    );
    expect(within(company).getByText('Sì')).toBeTruthy();
    fireEvent.click(within(company).getByRole('button', { name: 'Marco Ferraris' }));
    expect(await screen.findByRole('complementary', { name: 'Marco Ferraris' })).toBeTruthy();
  });

  it("links the CRM's source, as its licence asks", async () => {
    stubCRM();
    renderCRM();
    expect(await screen.findByRole('link', { name: 'Relaticle v3.14.1' })).toHaveProperty(
      'href',
      'https://github.com/relaticle/relaticle/tree/v3.14.1',
    );
    expect(screen.getByRole('link', { name: 'modifiche di Aura' })).toBeTruthy();
  });

  it("changes a person's company and adds a second email", async () => {
    const { sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Modifica' }));
    fireEvent.click(within(panel).getByRole('button', { name: 'Aggiungi' }));
    const emails = within(panel)
      .getAllByRole('textbox')
      .filter((box) => box.getAttribute('type') === 'email');
    const [first, second] = emails;
    const [removeFirst] = within(panel).getAllByRole('button', { name: 'Togli' });
    if (first === undefined || second === undefined || removeFirst === undefined)
      throw new Error('two emails, each with its remove button');
    fireEvent.change(second, { target: { value: 'marco@f.it' } });
    fireEvent.click(removeFirst);
    fireEvent.click(within(panel).getByRole('button', { name: 'Azienda' }));
    fireEvent.click(await screen.findByRole('option', { name: 'Cantine Dal Molin' }));
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[0]?.body).toEqual({
        company_id: 'c-2',
        custom_fields: { emails: ['marco@f.it'] },
      });
    });
  });

  it('creates a deal from the pipeline and stays on the pipeline', async () => {
    const { sent } = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    await screen.findByText('Linea di saldatura robotizzata');
    fireEvent.click(screen.getByRole('button', { name: 'Nuova trattativa' }));
    const form = await screen.findByRole('form', { name: 'Nuova trattativa' });
    fireEvent.change(within(form).getByLabelText('Nome'), { target: { value: 'Rinnovo' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[0]).toMatchObject({ method: 'POST', url: '/api/crm/opportunities' });
    });
    expect(screen.getByRole('radio', { name: 'Pipeline' }).getAttribute('aria-checked')).toBe(
      'true',
    );
  });

  it('edits a deal from its card: its company and amount, and nothing else', async () => {
    const { sent } = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    expect(screen.getByRole('button', { name: 'Nuova trattativa' })).toBeTruthy();
    fireEvent.click(await screen.findByText('Linea di saldatura robotizzata'));
    const panel = await screen.findByRole('complementary', {
      name: 'Linea di saldatura robotizzata',
    });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Modifica' }));
    expect(within(panel).getByRole('button', { name: 'Contatto' }).textContent).toContain(
      'Marco Ferraris',
    );
    fireEvent.click(within(panel).getByRole('button', { name: 'Azienda' }));
    fireEvent.click(await screen.findByRole('option', { name: 'Cantine Dal Molin' }));
    fireEvent.change(within(panel).getByLabelText('Importo'), { target: { value: '190000' } });
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[0]).toEqual({
        method: 'PATCH',
        url: '/api/crm/opportunities/d-1',
        body: { company_id: 'c-2', custom_fields: { amount: 190000 } },
      });
    });
  });

  it("adds a note to a contact, linked to it, beside the contact's own notes", async () => {
    const { urls, sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    expect(await within(panel).findByText('Chiamata con Marco')).toBeTruthy();
    expect(within(panel).getByText('<p>Vuole il preventivo</p>')).toBeTruthy();
    const notes = urls.find((url) => url.startsWith('/api/crm/notes?')) ?? '';
    expect(new URL(notes, 'http://x').searchParams.get('filter')).toBe(
      JSON.stringify({ people: { $in: ['p-1'] } }),
    );
    fireEvent.click(within(panel).getByRole('button', { name: 'Aggiungi una nota' }));
    expect(await within(panel).findByText('Nuova nota')).toBeTruthy();
    fireEvent.change(within(panel).getByLabelText('Titolo'), {
      target: { value: 'Visita in officina' },
    });
    fireEvent.change(within(panel).getByLabelText('Testo'), {
      target: { value: '<p>Ordine a gennaio</p>' },
    });
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[0]).toEqual({
        method: 'POST',
        url: '/api/crm/notes',
        body: {
          title: 'Visita in officina',
          custom_fields: { body: '<p>Ordine a gennaio</p>' },
          people_ids: ['p-1'],
        },
      });
    });
    expect(await within(panel).findByRole('button', { name: 'Aggiungi una nota' })).toBeTruthy();
  });

  it("changes a task's status in place, and edits its title alone", async () => {
    const { sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    expect(await within(panel).findByText('Scadenza 11 dic 2026')).toBeTruthy();
    fireEvent.click(within(panel).getByRole('combobox', { name: 'Stato di Richiamare Marco' }));
    fireEvent.click(await screen.findByRole('option', { name: 'Completata' }));
    await waitFor(() => {
      expect(sent[0]).toEqual({
        method: 'PATCH',
        url: '/api/crm/tasks/t-1',
        body: { custom_fields: { status: 'done' } },
      });
    });
    fireEvent.click(within(panel).getByRole('button', { name: 'Richiamare Marco' }));
    fireEvent.change(await within(panel).findByLabelText('Titolo'), {
      target: { value: 'Richiamare Marco lunedì' },
    });
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[1]).toEqual({
        method: 'PATCH',
        url: '/api/crm/tasks/t-1',
        body: { title: 'Richiamare Marco lunedì' },
      });
    });
  });

  it('exports the list as it is filtered, to a file named for the tab and the day', async () => {
    const { urls } = stubCRM();
    const blobs: Blob[] = [];
    vi.stubGlobal(
      'URL',
      Object.assign(URL, {
        createObjectURL: (blob: Blob) => {
          blobs.push(blob);
          return 'blob:x';
        },
        revokeObjectURL: () => undefined,
      }),
    );
    const names: string[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      names.push(this.download);
    });
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Oggi' }));
    fireEvent.click(screen.getByRole('button', { name: 'Esporta' }));
    await waitFor(() => {
      expect(click).toHaveBeenCalled();
    });
    expect(urls.at(-1)).toContain('filter=');
    const [blob] = blobs;
    if (blob === undefined) throw new Error('no file handed to the browser');
    const csv = await blob.text();
    // Blob.text() decodes UTF-8 and drops the BOM, which the export's own test pins.
    expect(csv.split('\r\n')[0]).toBe('Nome;Azienda;Qualifica;Email;Aggiunto;Ultima attività');
    expect(names[0]).toMatch(/^contatti-\d{4}-\d{2}-\d{2}\.csv$/);
    click.mockRestore();
  });

  it('says why an export failed', async () => {
    stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    stubCRM({ listStatus: 503 });
    fireEvent.click(screen.getByRole('button', { name: 'Esporta' }));
    expect(
      await screen.findByText('Il CRM del team non è installato o non è avviato.'),
    ).toBeTruthy();
  });
});
