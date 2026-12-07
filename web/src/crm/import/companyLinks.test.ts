import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ImportRow } from './csvImport';
import { companyHost } from './companyLinks';
import { runImport } from './importRunner';

/** A person whose file names their company. */
function person(line: number, company: string): ImportRow {
  return {
    line,
    cells: [],
    name: `P${String(line)}`,
    match: `p${String(line)}@x.it`,
    company,
    write: { name: `P${String(line)}` },
    problems: [],
  };
}

interface Call {
  readonly method: string;
  readonly path: string;
  readonly filter: unknown;
  readonly body: unknown;
}

/**
 * The daemon's routes over a CRM holding `companies`: the list answers Relaticle's filters as
 * measured (a name contained in any letter case, a domain among a company's own), a create
 * answers a new id, an upsert 201. `busy` makes the first company create answer 429.
 */
function stubCRM(companies: { id: string; name: string; domains: string[] }[], busy = false) {
  const calls: Call[] = [];
  let busyLeft = busy ? 1 : 0;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(
        typeof input === 'string' ? input : input instanceof URL ? input.href : input.url,
        'http://cockpit',
      );
      const raw = url.searchParams.get('filter');
      const filter: unknown = raw === null ? null : JSON.parse(raw);
      const body: unknown = typeof init?.body === 'string' ? JSON.parse(init.body) : null;
      const method = init?.method ?? 'GET';
      calls.push({ method, path: url.pathname, filter, body });
      const json = (status: number, payload: unknown, headers: Record<string, string> = {}) =>
        Promise.resolve(new Response(JSON.stringify(payload), { status, headers }));
      if (method === 'GET') {
        const f = filter as {
          name?: { $contains: string };
          custom_fields?: { domains: { $has_any: string[] } };
        };
        const items = companies
          .filter((c) =>
            f.name !== undefined
              ? c.name.toLowerCase().includes(f.name.$contains.toLowerCase())
              : c.domains.includes(f.custom_fields?.domains.$has_any[0] ?? ''),
          )
          .map((c) => ({ id: c.id, attributes: { name: c.name, custom_fields: {} } }));
        const shown = items.slice(0, 25);
        return json(200, {
          items: shown,
          page: 1,
          per_page: 25,
          total: items.length,
          has_more: items.length > shown.length,
        });
      }
      if (url.pathname === '/api/crm/companies') {
        if (busyLeft > 0) {
          busyLeft -= 1;
          return json(429, { error: 'crm_busy' }, { 'Retry-After': '2' });
        }
        return json(201, { data: { id: `new-${String(calls.length)}` } });
      }
      return json(201, { data: { id: 'person' } });
    }),
  );
  return calls;
}

const run = (rows: ImportRow[]) =>
  runImport('people', rows, {
    signal: new AbortController().signal,
    onProgress: () => undefined,
    wait: () => Promise.resolve(),
  });

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('a company cell', () => {
  it('reads a web address as a domain, anything else as a name', () => {
    expect(companyHost('acme.it')).toBe('acme.it');
    expect(companyHost('https://www.Cantine-DalMolin.it/chi-siamo')).toBe('cantine-dalmolin.it');
    expect(companyHost('Officine Meccaniche Ferraris')).toBe('');
    expect(companyHost('Ferraris S.p.A.')).toBe('');
  });
});

describe('a person linked to their company', () => {
  it('finds a company by its name in any letter case, and only an equal name', async () => {
    const calls = stubCRM([
      { id: 'c-ferraris', name: 'Officine Meccaniche Ferraris', domains: ['ferraris-om.it'] },
      { id: 'c-other', name: 'Officine Meccaniche Ferraris Due', domains: [] },
    ]);
    const result = await run([person(2, 'officine meccaniche  ferraris')]);
    expect(result.outcomes).toEqual([{ line: 2, status: 'created' }]);
    expect(calls.at(-1)?.body).toEqual({
      match: 'p2@x.it',
      name: 'P2',
      company_id: 'c-ferraris',
    });
    expect(result.companiesCreated).toBe(0);
  });

  it('finds one by its website, and asks the CRM once for rows naming the same company', async () => {
    const calls = stubCRM([
      { id: 'c-dm', name: 'Cantine Dal Molin', domains: ['cantinedalmolin.it'] },
    ]);
    await run([person(2, 'www.cantinedalmolin.it'), person(3, 'https://cantinedalmolin.it/')]);
    expect(calls.filter((c) => c.method === 'GET')).toHaveLength(1);
    expect(calls.filter((c) => c.path === '/api/crm/people/upsert').map((c) => c.body)).toEqual([
      { match: 'p2@x.it', name: 'P2', company_id: 'c-dm' },
      { match: 'p3@x.it', name: 'P3', company_id: 'c-dm' },
    ]);
  });

  it('creates a company it does not find, once, waiting out a busy CRM', async () => {
    const calls = stubCRM([], true);
    const result = await run([
      person(2, 'Nuova Srl'),
      person(3, 'nuova srl'),
      person(4, 'nuova.it'),
    ]);
    const creates = calls.filter((c) => c.path === '/api/crm/companies' && c.method === 'POST');
    expect(creates.map((c) => c.body)).toEqual([
      { name: 'Nuova Srl' },
      { name: 'Nuova Srl' },
      { name: 'nuova.it', custom_fields: { domains: ['nuova.it'] } },
    ]);
    expect(result.companiesCreated).toBe(2);
    expect(result.outcomes.every((o) => o.status === 'created')).toBe(true);
  });

  it('stops a row whose company name several companies hold, and goes on', async () => {
    const calls = stubCRM([
      { id: 'a', name: 'Rossi', domains: [] },
      { id: 'b', name: 'ROSSI', domains: [] },
    ]);
    const result = await run([person(2, 'Rossi'), person(3, '')]);
    expect(result.outcomes).toEqual([
      { line: 2, status: 'failed', code: 'crm_company_ambiguous', message: 'Rossi' },
      { line: 3, status: 'created' },
    ]);
    expect(calls.filter((c) => c.path === '/api/crm/people/upsert')).toHaveLength(1);
  });

  it('stops a row whose equal name may be past the first page, rather than create one more', async () => {
    const calls = stubCRM(
      Array.from({ length: 26 }, (_, i) => ({
        id: `c${String(i)}`,
        name: `Rossi ${String(i).padStart(2, '0')}`,
        domains: [],
      })),
    );
    const result = await run([person(2, 'Rossi')]);
    expect(result.outcomes).toEqual([
      { line: 2, status: 'failed', code: 'crm_company_unsure', message: 'Rossi' },
    ]);
    expect(calls.some((c) => c.method === 'POST')).toBe(false);
  });

  it('stops a row whose one equal name on the first page may have a twin past it', async () => {
    const calls = stubCRM([
      { id: 'rossi', name: 'Rossi', domains: [] },
      ...Array.from({ length: 25 }, (_, i) => ({
        id: `c${String(i)}`,
        name: `Rossi ${String(i).padStart(2, '0')}`,
        domains: [],
      })),
    ]);
    const result = await run([person(2, 'Rossi')]);
    expect(result.outcomes).toEqual([
      { line: 2, status: 'failed', code: 'crm_company_unsure', message: 'Rossi' },
    ]);
    expect(calls.filter((c) => c.method === 'POST')).toHaveLength(0);
  });
});
