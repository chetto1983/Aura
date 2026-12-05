import { describe, expect, it } from 'vitest';
import type { CRMRecord, CRMSchema } from './crmApi';
import { crmCSV } from './crmExport';
import { activityCondition, listFilter, NO_FILTERS, toggleFields } from './crmFilters';
import {
  entryHref,
  fieldKind,
  FORM_RELATIONS,
  formWrite,
  isNoop,
  listInputType,
  startForm,
} from './crmForm';

// Field types and values as Relaticle 3.14.1's schema and records gave them on 2026-12-05.
const SCHEMA: CRMSchema = {
  custom_fields: {
    job_title: { name: 'Qualifica', type: 'text' },
    emails: { name: 'Email', type: 'email' },
    phone_number: { name: 'Telefono', type: 'phone' },
    icp: { name: 'ICP', type: 'toggle' },
    amount: { name: 'Importo', type: 'currency' },
    close_date: { name: 'Chiusura', type: 'date' },
    stage: { name: 'Fase', type: 'select', options: [{ id: 'neg', label: 'Negoziazione' }] },
    notes: { name: 'Note', type: 'rich_editor' },
  },
};

const PERSON: CRMRecord = {
  id: 'p-1',
  attributes: {
    name: 'Marco Ferraris',
    created_at: '2026-12-05T14:26:22.000000Z',
    updated_at: '2026-12-05T15:00:00.000000Z',
    custom_fields: {
      job_title: 'CEO',
      emails: [{ id: 'm@f.it', label: 'm@f.it' }],
      phone_number: [],
      icp: null,
      amount: 185000,
      close_date: '2026-12-22T00:00:00.000000Z',
      stage: { id: 'neg', label: 'Negoziazione' },
    },
  },
  company: { id: 'c-1', name: 'Officine' },
};

describe('the record form', () => {
  it('edits each field type in the input it takes', () => {
    const kinds = Object.fromEntries(
      Object.entries(SCHEMA.custom_fields).map(([code, field]) => [code, fieldKind(field)]),
    );
    expect(kinds).toEqual({
      job_title: 'text',
      emails: 'list',
      phone_number: 'list',
      icp: 'toggle',
      amount: 'number',
      close_date: 'date',
      stage: 'select',
      notes: 'readonly',
    });
    expect(listInputType({ name: '', type: 'phone' })).toBe('tel');
    expect(listInputType({ name: '', type: 'email' })).toBe('email');
    expect(listInputType({ name: '', type: 'link' })).toBe('url');
    expect(listInputType({ name: '', type: 'domain' })).toBe('text');
  });

  it('starts from the record as Relaticle reads it', () => {
    expect(startForm(PERSON, SCHEMA)).toEqual({
      name: 'Marco Ferraris',
      company: { id: 'c-1', name: 'Officine' },
      contact: null,
      fields: {
        job_title: 'CEO',
        emails: ['m@f.it'],
        phone_number: [],
        icp: false,
        amount: '185000',
        close_date: '2026-12-22',
        stage: 'neg',
        notes: '',
      },
    });
    expect(startForm(undefined, undefined)).toEqual({
      name: '',
      company: null,
      contact: null,
      fields: {},
    });
  });

  it('sends only what changed, each value as Relaticle writes it', () => {
    const start = startForm(PERSON, SCHEMA);
    expect(isNoop(formWrite(start, start, SCHEMA, false, ['company']))).toBe(true);
    const edited = {
      ...start,
      company: { id: 'c-2', name: 'Altra' },
      fields: {
        ...start.fields,
        job_title: '  ',
        emails: ['m@f.it', ' nuova@f.it ', ''],
        icp: true,
        amount: '190000',
        close_date: '',
        stage: '',
      },
    };
    expect(formWrite(start, edited, SCHEMA, false, ['company'])).toEqual({
      company_id: 'c-2',
      custom_fields: {
        job_title: null,
        emails: ['m@f.it', 'nuova@f.it'],
        icp: true,
        amount: 190000,
        close_date: null,
        stage: null,
      },
    });
    expect(formWrite(start, { ...start, name: 'Marco F.' }, SCHEMA, false, [])).toEqual({
      name: 'Marco F.',
    });
  });

  it('creates a record with its name and the fields given, never the empty ones', () => {
    const blank = startForm(undefined, SCHEMA);
    const filled = { ...blank, name: ' Laura ', fields: { ...blank.fields, job_title: 'CFO' } };
    expect(formWrite(blank, filled, SCHEMA, true, ['company'])).toEqual({
      name: 'Laura',
      custom_fields: { job_title: 'CFO' },
    });
  });

  it("writes a deal's company and contact by their ids, only when they change", () => {
    const start = startForm({ ...PERSON, contact: { id: 'p-1', name: 'Laura' } }, SCHEMA);
    const relinked = { ...start, contact: { id: 'p-2', name: 'Paolo' } };
    expect(formWrite(start, relinked, SCHEMA, false, FORM_RELATIONS.opportunities)).toEqual({
      contact_id: 'p-2',
    });
    // A person's form takes no contact: a stray one in the form is never written.
    expect(isNoop(formWrite(start, relinked, SCHEMA, false, FORM_RELATIONS.people))).toBe(true);
    const blank = startForm(undefined, SCHEMA);
    const deal = { ...blank, name: 'Rinnovo', company: { id: 'c-1', name: 'Officine' } };
    expect(formWrite(blank, deal, SCHEMA, true, FORM_RELATIONS.opportunities)).toEqual({
      name: 'Rinnovo',
      company_id: 'c-1',
    });
  });

  it('links a mail, a call, a domain and an http link, and nothing else', () => {
    expect(entryHref({ name: '', type: 'email' }, 'a@b.it')).toBe('mailto:a@b.it');
    expect(entryHref({ name: '', type: 'phone' }, '+3901')).toBe('tel:+3901');
    expect(entryHref({ name: '', type: 'domain' }, 'acme.it')).toBe('https://acme.it');
    expect(entryHref({ name: '', type: 'domain' }, 'javascript:alert(1)')).toBeNull();
    expect(entryHref({ name: '', type: 'link' }, 'https://x.it/a')).toBe('https://x.it/a');
    expect(entryHref({ name: '', type: 'link' }, 'javascript:alert(1)')).toBeNull();
    expect(entryHref({ name: '', type: 'text' }, 'x')).toBeNull();
  });
});

describe('the list filters', () => {
  // Saturday 5 December 2026, 15:30 local time: the week began on Monday 30 November.
  const now = new Date(2026, 11, 5, 15, 30);

  it('bounds last activity at local midnight, the week starting on Monday', () => {
    const bound = (range: Parameters<typeof activityCondition>[0]) =>
      activityCondition(range, now).updated_at as Record<string, string>;
    expect(bound('today')).toEqual({ $gte: new Date(2026, 11, 5).toISOString() });
    expect(bound('thisWeek')).toEqual({ $gte: new Date(2026, 10, 30).toISOString() });
    expect(bound('beforeThisWeek')).toEqual({ $lt: new Date(2026, 10, 30).toISOString() });
    expect(bound('beforeThisMonth')).toEqual({ $lt: new Date(2026, 11, 1).toISOString() });
    expect(bound('beforeLastMonth')).toEqual({ $lt: new Date(2026, 10, 1).toISOString() });
    const sunday = new Date(2026, 11, 6, 9);
    expect(activityCondition('thisWeek', sunday).updated_at).toEqual({
      $gte: new Date(2026, 10, 30).toISOString(),
    });
    const monday = new Date(2026, 11, 7, 0, 5);
    expect(activityCondition('thisWeek', monday).updated_at).toEqual({
      $gte: new Date(2026, 11, 7).toISOString(),
    });
  });

  it('sends nothing, one condition, or all of them under $and', () => {
    expect(listFilter(NO_FILTERS, now)).toBeNull();
    expect(listFilter({ activity: null, toggles: ['icp'] }, now)).toEqual({
      custom_fields: { icp: { $eq: true } },
    });
    expect(listFilter({ activity: 'today', toggles: ['icp'] }, now)).toEqual({
      $and: [{ custom_fields: { icp: { $eq: true } } }, activityCondition('today', now)],
    });
  });

  it("offers each of the schema's yes/no fields as a filter", () => {
    expect(toggleFields(SCHEMA)).toEqual([['icp', 'ICP']]);
    expect(toggleFields(undefined)).toEqual([]);
  });
});

describe('the export', () => {
  const headers = {
    name: 'Nome',
    company: 'Azienda',
    created: 'Aggiunto',
    updated: 'Ultima attività',
  };

  it('writes a row per record, split on ; for an Italian spreadsheet', () => {
    const csv = crmCSV(
      'people',
      [PERSON],
      { custom_fields: { job_title: SCHEMA.custom_fields.job_title ?? { name: '', type: '' } } },
      headers,
      'it',
    );
    expect(csv).toBe(
      '﻿Nome;Azienda;Qualifica;Aggiunto;Ultima attività\r\n' +
        'Marco Ferraris;Officine;CEO;2026-12-05T14:26:22.000000Z;2026-12-05T15:00:00.000000Z\r\n',
    );
  });

  it('quotes what would split a cell, and defuses a formula', () => {
    const tricky: CRMRecord = {
      ...PERSON,
      company: null,
      attributes: { ...PERSON.attributes, name: '=HYPERLINK("x")', custom_fields: {} },
    };
    const csv = crmCSV('companies', [tricky], { custom_fields: {} }, headers, 'en');
    expect(csv.split('\r\n')[1]).toBe(
      `"'=HYPERLINK(""x"")",2026-12-05T14:26:22.000000Z,2026-12-05T15:00:00.000000Z`,
    );
  });
});
