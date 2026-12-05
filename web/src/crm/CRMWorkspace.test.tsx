import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import CRMWorkspace from './CRMWorkspace';
import i18n from '@/i18n/i18n';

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

const SCHEMAS: Record<string, unknown> = {
  people: { custom_fields: { job_title: { name: 'Qualifica', type: 'text' } } },
  companies: { custom_fields: {} },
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

function stubCRM(opts: { readonly listStatus?: number } = {}) {
  const urls: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      urls.push(url);
      const path = url.split('?')[0] ?? '';
      const json = (body: unknown, status = 200) =>
        Promise.resolve(new Response(JSON.stringify(body), { status }));
      const schema = /\/api\/crm\/schema\/(\w+)$/.exec(path);
      if (schema) return json(SCHEMAS[schema[1] ?? '']);
      if (path === '/api/crm/people/p-1') return json({ data: PEOPLE[0] });
      if (path === '/api/crm/opportunities/d-1') return json({ data: DEALS[0] });
      if (opts.listStatus !== undefined) return json({ error: 'crm_unavailable' }, opts.listStatus);
      if (path === '/api/crm/people') return json(page(url.includes('q=Nessuno') ? [] : PEOPLE));
      if (path === '/api/crm/opportunities') return json(page(DEALS));
      return json(page([]));
    }),
  );
  return urls;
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
    expect(screen.getByText('Officine Meccaniche Ferraris')).toBeTruthy();
    expect(screen.getByText('1 record')).toBeTruthy();
    fireEvent.click(cell);
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    expect(await within(panel).findByText('Amministratore delegato')).toBeTruthy();
    expect(within(panel).getByText('Qualifica')).toBeTruthy();
    fireEvent.click(within(panel).getByRole('button', { name: 'Chiudi' }));
    expect(screen.queryByRole('complementary')).toBeNull();
  });

  it('sends the search to the server and says when nothing matches', async () => {
    const urls = stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.change(screen.getByPlaceholderText('Cerca per nome'), {
      target: { value: 'Nessuno' },
    });
    expect(await screen.findByText('Nessun record corrisponde a "Nessuno".')).toBeTruthy();
    expect(urls.some((url) => url.includes('q=Nessuno'))).toBe(true);
  });

  it('shows the deals by the schema stages, each with its count and total', async () => {
    stubCRM();
    renderCRM();
    await screen.findByText('Marco Ferraris');
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    expect(await screen.findByText('Linea di saldatura robotizzata')).toBeTruthy();
    expect(screen.getByText('Prospezione')).toBeTruthy();
    expect(screen.getByText('1 trattativa · 185.000')).toBeTruthy();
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
});
