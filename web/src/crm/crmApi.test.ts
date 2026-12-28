import { afterEach, describe, expect, it, vi } from 'vitest';
import type { TFunction } from 'i18next';
import {
  closeDateOf,
  fetchAllRecords,
  fetchCRMList,
  fetchCRMRecord,
  fieldText,
  firstValue,
  moveDeal,
  uploadCRMFile,
  type CRMEntity,
  type CRMRecord,
} from './crmApi';
import {
  avatarHue,
  crmColumns,
  crmErrorText,
  crmRow,
  initials,
  relativeTime,
  dealCard,
  formatAmount,
  historyValue,
  guardPipeline,
  NO_STAGE,
  stageColumns,
} from './crmModel';
import { HttpError } from '@/api/json';
import i18n from '@/i18n/i18n';
import { localDay } from '@/lib/day';

// Fixtures in the shape Relaticle 3.14.1 answered on 2026-12-05 through /api/crm.
const PERSON: CRMRecord = {
  id: '01m939jmk5t7fp7aa8he4zch2q',
  attributes: {
    name: 'Marco Ferraris',
    company_id: '01m939j6cxwczqtsb6x59v4x6s',
    created_at: '2026-12-05T14:26:22.000000Z',
    updated_at: '2026-12-05T14:26:22.000000Z',
    custom_fields: {
      emails: [{ id: 'm.ferraris@ferraris-om.it', label: 'm.ferraris@ferraris-om.it' }],
      job_title: 'Amministratore delegato',
      linkedin: [],
      phone_number: [{ id: '+390115550123', label: '+390115550123' }],
    },
  },
  company: { id: '01m939j6cxwczqtsb6x59v4x6s', name: 'Officine Meccaniche Ferraris' },
};

const DEAL: CRMRecord = {
  id: '01m939k256s10kt89wwrpw6ycg',
  attributes: {
    name: 'Linea di saldatura robotizzata',
    company_id: '01m939j6cxwczqtsb6x59v4x6s',
    contact_id: '01m939jmk5t7fp7aa8he4zch2q',
    created_at: '2026-12-05T14:26:36.000000Z',
    updated_at: '2026-12-05T14:26:36.000000Z',
    custom_fields: {
      amount: 185000,
      close_date: '2026-12-22T00:00:00.000000Z',
      stage: { id: 'neg', label: 'Negoziazione/Revisione' },
    },
  },
  company: { id: '01m939j6cxwczqtsb6x59v4x6s', name: 'Officine Meccaniche Ferraris' },
  contact: { id: '01m939jmk5t7fp7aa8he4zch2q', name: 'Marco Ferraris' },
};

const t = ((key: string, options?: Record<string, unknown>) =>
  options === undefined ? key : `${key} ${JSON.stringify(options)}`) as unknown as TFunction;

function respond(...pages: readonly unknown[]) {
  const spy = vi.fn((_input: RequestInfo | URL, _init?: RequestInit) =>
    Promise.resolve(new Response(JSON.stringify(pages[spy.mock.calls.length - 1] ?? {}))),
  );
  vi.stubGlobal('fetch', spy);
  return spy;
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('the CRM reads', () => {
  it('asks a list for its page, its search and the relations a row shows', async () => {
    const spy = respond({ items: [], page: 2, per_page: 25, total: 0, has_more: false });
    await fetchCRMList('people', { page: 2, q: '  Ferraris ' });
    expect(spy.mock.calls[0]?.[0]).toBe('/api/crm/people?page=2&q=Ferraris&include=company');
  });

  it('leaves the first page and an empty search out of the address', async () => {
    const spy = respond({ items: [], page: 1, per_page: 25, total: 0, has_more: false });
    await fetchCRMList('companies', { page: 1, q: ' ' });
    expect(spy.mock.calls[0]?.[0]).toBe(
      '/api/crm/companies?include=peopleCount%2CopportunitiesCount',
    );
  });

  it('reads a record with its relations, its id escaped', async () => {
    const spy = respond({ data: PERSON });
    await fetchCRMRecord('people', 'a/b', ['company', 'notes']);
    expect(spy.mock.calls[0]?.[0]).toBe('/api/crm/people/a%2Fb?include=company,notes');
  });

  it('reads a whole list page by page until the last, saying how far it has come', async () => {
    const page = (has_more: boolean) => ({
      items: [DEAL],
      page: 1,
      per_page: 25,
      total: 2,
      has_more,
    });
    const spy = respond(page(true), page(false));
    const seen: { done: number; total: number }[] = [];
    const items = await fetchAllRecords('opportunities', {}, { onPage: (p) => seen.push(p) });
    expect(spy).toHaveBeenCalledTimes(2);
    expect(items).toEqual([DEAL, DEAL]);
    expect(seen).toEqual([
      { done: 1, total: 2 },
      { done: 2, total: 2 },
    ]);
  });

  it('reads past the eight pages it once stopped at', async () => {
    const page = (has_more: boolean) => ({
      items: [DEAL],
      page: 1,
      per_page: 25,
      total: 12,
      has_more,
    });
    respond(...Array.from({ length: 11 }, () => page(true)), page(false));
    expect(await fetchAllRecords('opportunities')).toHaveLength(12);
  });

  it('stops between pages when asked, without reading the next', async () => {
    const page = { items: [DEAL], page: 1, per_page: 25, total: 3, has_more: true };
    const spy = respond(page, page, page);
    const stop = new AbortController();
    await expect(
      fetchAllRecords(
        'opportunities',
        {},
        {
          signal: stop.signal,
          onPage: () => {
            stop.abort();
          },
        },
      ),
    ).rejects.toMatchObject({ name: 'AbortError' });
    expect(spy).toHaveBeenCalledTimes(1);
  });

  it('moves a deal by writing its stage alone', async () => {
    const spy = respond({ id: 'd1' });
    await moveDeal('d1', 'neg');
    const [url, init] = spy.mock.calls[0] ?? [];
    expect(url).toBe('/api/crm/opportunities/d1');
    expect(init?.method).toBe('PATCH');
    expect(JSON.parse(init?.body as string)).toEqual({ custom_fields: { stage: 'neg' } });
  });
});

describe('the CRM values', () => {
  it('shows a field by its text, a choice by its label, a list joined', () => {
    expect(fieldText('CFO')).toBe('CFO');
    expect(fieldText(12)).toBe('12');
    expect(fieldText(true)).toBe('true');
    expect(fieldText({ id: 'x', label: 'Prospezione' })).toBe('Prospezione');
    expect(
      fieldText([
        { id: 'a', label: 'a.it' },
        { id: 'b', label: 'b.it' },
      ]),
    ).toBe('a.it, b.it');
    expect(fieldText(null)).toBe('');
    expect(fieldText(undefined)).toBe('');
    expect(firstValue('not a list')).toBe('');
    expect(firstValue([])).toBe('');
  });

  it('turns a person, a company and a deal into the row their table shows', () => {
    const context = { language: 'it', now: Date.parse('2026-12-05T16:26:22Z'), t };
    expect(crmRow('people', PERSON, context)).toEqual({
      id: PERSON.id,
      name: 'Marco Ferraris',
      subtitle:
        'crm.row.roleAt {"role":"Amministratore delegato","company":"Officine Meccaniche Ferraris"}',
      badges: [],
      email: 'm.ferraris@ferraris-om.it',
      phone: '+39 011 555 0123',
      updated: '2 ore fa',
    });
    const company: CRMRecord = {
      id: 'c',
      attributes: {
        name: 'Cantine Dal Molin',
        created_at: '2026-12-05T14:26:08.000000Z',
        updated_at: '2026-12-05T14:26:08.000000Z',
        custom_fields: {
          domains: [{ id: 'cantinedalmolin.it', label: 'cantinedalmolin.it' }],
          icp: true,
        },
        people_count: 1,
        opportunities_count: 2,
      },
    };
    expect(crmRow('companies', company, context, [['icp', 'ICP']])).toMatchObject({
      subtitle: 'cantinedalmolin.it',
      badges: ['ICP'],
      people: 1,
      deals: 2,
    });
    const tagged: CRMRecord = {
      ...company,
      attributes: {
        ...company.attributes,
        custom_fields: {
          icp: true,
          tags: [
            { id: 't1', label: 'Fiera' },
            { id: 't2', label: 'Web' },
          ],
        },
      },
    };
    expect(crmRow('companies', tagged, context, [['icp', 'ICP']], ['tags']).badges).toEqual([
      'ICP',
      'Fiera',
      'Web',
    ]);
    expect(crmRow('opportunities', DEAL, context)).toMatchObject({
      stage: 'Negoziazione/Revisione',
      amount: '185.000',
      close_date: '22 dic 2026',
    });
    expect(crmRow('people', { ...PERSON, company: null }, context).subtitle).toBe(
      'Amministratore delegato',
    );
  });

  it('says when a record last changed in words, from minutes to years', () => {
    const now = Date.parse('2026-12-05T12:00:00Z');
    const ago = (ms: number) => relativeTime(new Date(now - ms).toISOString(), now, 'en');
    expect(ago(0)).toBe('now');
    expect(ago(5 * 60_000)).toBe('5 minutes ago');
    expect(ago(3 * 3_600_000)).toBe('3 hours ago');
    expect(ago(86_400_000)).toBe('yesterday');
    expect(ago(60 * 86_400_000)).toBe('2 months ago');
    expect(ago(800 * 86_400_000)).toBe('2 years ago');
  });

  it("reads 'ora' for a moment less than a minute away, ahead or behind", () => {
    const now = Date.parse('2026-12-27T23:33:50Z');
    const at = (ms: number) => relativeTime(new Date(now + ms).toISOString(), now, 'it');
    expect([at(45_000), at(-45_000), at(59_999), at(-59_999)]).toEqual([
      'ora',
      'ora',
      'ora',
      'ora',
    ]);
    expect(at(60_000)).toBe('tra 1 minuto');
    expect(at(-60_000)).toBe('1 minuto fa');
  });

  it('draws an avatar from a name, the same colour every time', () => {
    expect(initials('Marco Ferraris')).toBe('MF');
    expect(initials('[aura-misura] Prova formati')).toBe('PF');
    expect(initials('Acme')).toBe('A');
    expect(avatarHue('Marco Ferraris')).toBe(avatarHue('Marco Ferraris'));
    expect(avatarHue('Marco Ferraris')).toBeGreaterThanOrEqual(0);
    expect(avatarHue('Marco Ferraris')).toBeLessThan(360);
  });

  it('gives each entity the name column and its own', () => {
    expect(crmColumns('people', t).map((c) => c.id)).toEqual(['name', 'email', 'phone', 'updated']);
    expect(crmColumns('companies', t)).toHaveLength(4);
    expect(crmColumns('opportunities', t)).toHaveLength(5);
    const cell = () => null;
    expect(crmColumns('people', t, { nameCell: cell })[0]?.cell).toBe(cell);
    expect(crmColumns('opportunities', t, { nameCell: cell })[0]?.cell).toBeUndefined();
    expect(crmColumns('opportunities', t, { stageCell: cell })[2]).toMatchObject({
      id: 'stage',
      cell,
    });
  });

  it('keeps the name and one column on a phone', () => {
    const narrow = (entity: CRMEntity) => crmColumns(entity, t, { narrow: true }).map((c) => c.id);
    expect(narrow('people')).toEqual(['name', 'phone']);
    expect(narrow('companies')).toEqual(['name', 'deals']);
    expect(narrow('opportunities')).toEqual(['name', 'amount']);
  });

  it('formats an amount in the currency Relaticle names, grouped at every size, and a day', () => {
    expect(formatAmount(185000, 'it')).toBe('185.000');
    expect(formatAmount(9400, 'it')).toBe('9.400');
    expect(formatAmount(9400, 'en')).toBe('9,400');
    expect(formatAmount(9400, 'it', 'EUR')).toBe('9.400\u00a0€');
    expect(formatAmount(9400.6, 'en', 'USD')).toBe('$9,401');
    expect(closeDateOf(DEAL)).toBe('2026-12-22');
    expect(localDay(new Date(2026, 0, 5, 23, 59).getTime())).toBe('2026-01-05');
  });

  it('shows a changed value as the panel does, an amount to the cent', () => {
    expect(historyValue('185000.5', 'currency', 'it', 'EUR')).toBe('185.000,50\u00a0€');
    expect(historyValue('9400', 'currency', 'it')).toBe('9.400');
    expect(historyValue('2027-01-15', 'date', 'it')).toBe('15 gen 2027');
    expect(historyValue('2027-01-15 00:00:00', 'date', 'it')).toBe('15 gen 2027');
    expect(historyValue('+393397440232', 'phone', 'it')).toBe('+39 339 744 0232');
    // What does not parse as its type stays as Relaticle wrote it.
    expect(historyValue('n/d', 'currency', 'it', 'EUR')).toBe('n/d');
    expect(historyValue('', 'currency', 'it', 'EUR')).toBe('');
    expect(historyValue('domani', 'date', 'it')).toBe('domani');
    expect(historyValue('185000.5', undefined, 'it')).toBe('185000.5');
  });
});

describe('the pipeline', () => {
  const stages = [
    { id: 'pro', label: 'Prospezione' },
    { id: 'neg', label: 'Negoziazione/Revisione' },
  ];

  it('puts a deal in its stage, and a deal without one in a column of its own', () => {
    const card = dealCard(DEAL);
    expect(card).toMatchObject({
      column: 'neg',
      amount: 185000,
      closeDate: '2026-12-22',
      contact: 'Marco Ferraris',
    });
    const stageless = dealCard({
      ...DEAL,
      id: 'x',
      attributes: { ...DEAL.attributes, custom_fields: {} },
    });
    expect(stageless).toMatchObject({ column: NO_STAGE, amount: 0, closeDate: '' });
    const summary = (count: number, amount: number) => `${String(count)}/${String(amount)}`;
    expect(stageColumns(stages, [card], summary, 'none').map((c) => c.id)).toEqual(['pro', 'neg']);
    const columns = stageColumns(stages, [card, stageless], summary, 'none');
    // Until Relaticle's totals are in, a label counts the loaded cards; an empty stage says 0.
    expect(columns.map((c) => c.label)).toEqual([
      'Prospezione\n0/0',
      'Negoziazione/Revisione\n1/185000',
      'none\n1/0',
    ]);
  });

  it('counts a stage as Relaticle does over the whole CRM once its totals are in', () => {
    const card = dealCard(DEAL);
    const stageless = dealCard({
      ...DEAL,
      id: 'x',
      attributes: { ...DEAL.attributes, custom_fields: {} },
    });
    const totals = [
      { label: 'Negoziazione/Revisione', count: 240, total_amount: 9_100_000 },
      { label: 'Unspecified', count: 3, total_amount: 0 },
    ];
    const summary = (count: number, amount: number) => `${String(count)}/${String(amount)}`;
    const shown = stageColumns(stages, [card, stageless], summary, 'none', totals).map(
      (column) => column.label,
    );
    // A stage with no row has no deal in the CRM, whatever the loaded cards say.
    expect(shown).toEqual(['Prospezione\n0/0', 'Negoziazione/Revisione\n240/9100000', 'none\n3/0']);
  });

  it('lets the widget move a deal to another stage and do nothing else', () => {
    const handlers = new Map<string, (data: unknown) => unknown>();
    const kanban = {
      intercept: (action: string, handler: (data: unknown) => unknown) => {
        handlers.set(action, handler);
      },
      getCards: () => [{ id: 'd1', column: 'pro' }],
    };
    const moved: string[] = [];
    guardPipeline(kanban as never, (id, stage) => moved.push(`${id}>${stage}`));
    const run = (action: string, data: unknown) => handlers.get(action)?.(data);
    for (const action of ['add-card', 'update-card', 'duplicate-card', 'delete-card'])
      expect(run(action, { id: 'd1', card: {} })).toBe(false);
    expect(run('move-card', { id: 'd1', column: 'pro', before: null })).toBe(false);
    expect(run('move-card', { id: 'd1' })).toBe(false);
    expect(run('move-card', { id: 'd1', column: NO_STAGE })).toBe(false);
    expect(moved).toEqual([]);
    expect(run('move-card', { id: 'd1', column: 'neg', before: null })).toBe(true);
    expect(moved).toEqual(['d1>neg']);
  });

  it('lets no column take a card of its own making', () => {
    const columns = stageColumns(stages, [dealCard(DEAL)], () => '', 'none');
    expect(columns.every((column) => column.addCard === false)).toBe(true);
  });
});

describe('a file upload the proxy refuses', () => {
  it('is a file too large, not a text too long', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, { status: 413 })));
    await expect(uploadCRMFile(new File(['x'], 'a.pdf'))).rejects.toMatchObject({
      status: 413,
      reason: 'crm_file_too_large',
    });
  });
});

describe('a failed read', () => {
  it('says what the route said, and something when it said nothing known', () => {
    expect(crmErrorText(new HttpError(422, 'crm_refused', 'Persona non trovata.'), t)).toBe(
      'crm.errors.crm_refused {"message":"Persona non trovata.","defaultValue":"crm.errors.generic"}',
    );
    expect(crmErrorText(new Error('boom'), t)).toBe('crm.errors.generic');
  });

  it('tells a person that a text is too long, in their language', async () => {
    const tooLong = new HttpError(413, 'crm_too_long');
    await i18n.changeLanguage('it');
    expect(crmErrorText(tooLong, i18n.t)).toMatch(/^Il testo è troppo lungo/);
    await i18n.changeLanguage('en');
    expect(crmErrorText(tooLong, i18n.t)).toMatch(/^The text is too long/);
  });

  it('says the same of a 413 that is not the route’s own: a proxy refuses with no code', async () => {
    await i18n.changeLanguage('it');
    expect(crmErrorText(new HttpError(413), i18n.t)).toMatch(/^Il testo è troppo lungo/);
    await i18n.changeLanguage('en');
    expect(crmErrorText(new HttpError(413), i18n.t)).toMatch(/^The text is too long/);
  });
});
