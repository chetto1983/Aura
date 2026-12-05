import { afterEach, describe, expect, it, vi } from 'vitest';
import type { TFunction } from 'i18next';
import {
  closeDateOf,
  fetchAllOpportunities,
  fetchCRMList,
  fetchCRMRecord,
  fieldText,
  firstValue,
  PIPELINE_MAX_PAGES,
  type CRMRecord,
} from './crmApi';
import {
  crmColumns,
  crmErrorText,
  crmRow,
  dealCard,
  formatAmount,
  localDay,
  NO_STAGE,
  stageColumns,
} from './crmModel';
import { HttpError } from '@/api/json';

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
  const spy = vi.fn((_input: RequestInfo | URL) =>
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

  it('reads the whole pipeline page by page until the last', async () => {
    const page = (has_more: boolean) => ({
      items: [DEAL],
      page: 1,
      per_page: 25,
      total: 2,
      has_more,
    });
    const spy = respond(page(true), page(false));
    const result = await fetchAllOpportunities();
    expect(spy).toHaveBeenCalledTimes(2);
    expect(result).toEqual({ items: [DEAL, DEAL], truncated: false });
  });

  it('says the pipeline is cut short past its page bound', async () => {
    const page = { items: [DEAL], page: 1, per_page: 25, total: 999, has_more: true };
    respond(...Array.from({ length: PIPELINE_MAX_PAGES }, () => page));
    const result = await fetchAllOpportunities();
    expect(result.truncated).toBe(true);
    expect(result.items).toHaveLength(PIPELINE_MAX_PAGES);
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
    expect(crmRow('people', PERSON, 'it')).toEqual({
      id: PERSON.id,
      name: 'Marco Ferraris',
      company: 'Officine Meccaniche Ferraris',
      job_title: 'Amministratore delegato',
      email: 'm.ferraris@ferraris-om.it',
      phone: '+390115550123',
      updated: '5 dic 2026',
    });
    const company: CRMRecord = {
      id: 'c',
      attributes: {
        name: 'Cantine Dal Molin',
        created_at: '2026-12-05T14:26:08.000000Z',
        updated_at: '2026-12-05T14:26:08.000000Z',
        custom_fields: { domains: [{ id: 'cantinedalmolin.it', label: 'cantinedalmolin.it' }] },
        people_count: 1,
        opportunities_count: 2,
      },
    };
    expect(crmRow('companies', company, 'it')).toMatchObject({
      domain: 'cantinedalmolin.it',
      people: 1,
      deals: 2,
    });
    expect(crmRow('opportunities', DEAL, 'it')).toMatchObject({
      stage: 'Negoziazione/Revisione',
      amount: '185.000',
      close_date: '22 dic 2026',
    });
  });

  it('gives each entity the name column and its own', () => {
    expect(crmColumns('people', t).map((c) => c.id)).toEqual([
      'name',
      'company',
      'job_title',
      'email',
      'phone',
      'updated',
    ]);
    expect(crmColumns('companies', t)).toHaveLength(5);
    expect(crmColumns('opportunities', t)).toHaveLength(5);
  });

  it('formats an amount without a currency Relaticle does not store, and a day as it is named', () => {
    expect(formatAmount(185000, 'it')).toBe('185.000');
    expect(formatAmount(9400, 'en')).toBe('9,400');
    expect(closeDateOf(DEAL)).toBe('2026-12-22');
    expect(localDay(new Date(2026, 0, 5, 23, 59).getTime())).toBe('2026-01-05');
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
    expect(columns.map((c) => c.label)).toEqual(['Prospezione', 'Negoziazione/Revisione', 'none']);
    const [, negotiation] = columns;
    const total = negotiation?.summaries?.[0];
    if (negotiation === undefined || total === undefined) throw new Error('no stage summary');
    expect(total.format?.(total.calculate([card, card], negotiation), negotiation)).toBe(
      '2/370000',
    );
  });
});

describe('a failed read', () => {
  it('says what the route said, and something when it said nothing known', () => {
    expect(crmErrorText(new HttpError(422, 'crm_refused', 'Persona non trovata.'), t)).toBe(
      'crm.errors.crm_refused {"message":"Persona non trovata.","defaultValue":"crm.errors.generic"}',
    );
    expect(crmErrorText(new Error('boom'), t)).toBe('crm.errors.generic');
  });
});
