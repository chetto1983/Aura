import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CRMRecord, CRMSchema } from './crmApi';
import { crmCSV } from './crmExport';
import { activityCondition, listFilter, NO_FILTERS, toggleFields } from './crmFilters';
import {
  entryHref,
  fieldKind,
  formWrite,
  isNoop,
  listInputType,
  startForm,
  unwritablePhones,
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

const NOTE_SCHEMA: CRMSchema = {
  custom_fields: { body: { name: 'Testo', type: 'rich-editor' } },
};

const TASK_SCHEMA: CRMSchema = {
  custom_fields: { due_date: { name: 'Scadenza', type: 'date-time' } },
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

afterEach(() => {
  vi.restoreAllMocks();
});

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
    expect(fieldKind({ name: '', type: 'rich-editor' })).toBe('rich');
    expect(fieldKind({ name: '', type: 'date-time' })).toBe('date');
    expect(listInputType({ name: '', type: 'phone' })).toBe('tel');
    expect(listInputType({ name: '', type: 'email' })).toBe('email');
    expect(listInputType({ name: '', type: 'link' })).toBe('url');
    expect(listInputType({ name: '', type: 'domain' })).toBe('text');
  });

  it('starts from the record as Relaticle reads it', () => {
    expect(startForm('people', PERSON, SCHEMA)).toEqual({
      name: 'Marco Ferraris',
      company: { id: 'c-1', name: 'Officine' },
      contact: null,
      assignee: '',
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
    expect(startForm('people', undefined, undefined)).toEqual({
      name: '',
      company: null,
      contact: null,
      assignee: '',
      fields: {},
    });
  });

  it("writes a task's assignee only where it is chosen or changed", () => {
    const task = { id: 't-1', attributes: { title: 'Richiamare', custom_fields: {} } };
    const fresh = startForm('tasks', undefined, undefined);
    expect(formWrite(fresh, { ...fresh, name: 'R' }, undefined, true, 'tasks')).toEqual({
      title: 'R',
    });
    expect(
      formWrite(fresh, { ...fresh, name: 'R', assignee: 'u-1' }, undefined, true, 'tasks'),
    ).toEqual({ title: 'R', assignee_ids: ['u-1'] });
    const start = startForm(
      'tasks',
      { ...task, assignees: [{ id: 'u-1', name: 'carla' }] } as unknown as CRMRecord,
      undefined,
    );
    expect(start.assignee).toBe('u-1');
    expect(isNoop(formWrite(start, start, undefined, false, 'tasks'))).toBe(true);
    expect(formWrite(start, { ...start, assignee: 'u-2' }, undefined, false, 'tasks')).toEqual({
      assignee_ids: ['u-2'],
    });
    expect(formWrite(start, { ...start, assignee: '' }, undefined, false, 'tasks')).toEqual({
      assignee_ids: [],
    });
    expect(formWrite(fresh, { ...fresh, assignee: 'u-1' }, undefined, false, 'people')).toEqual({});
  });

  it('sends only what changed, each value as Relaticle writes it', () => {
    const start = startForm('people', PERSON, SCHEMA);
    expect(isNoop(formWrite(start, start, SCHEMA, false, 'people'))).toBe(true);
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
    expect(formWrite(start, edited, SCHEMA, false, 'people')).toEqual({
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
    expect(formWrite(start, { ...start, name: 'Marco F.' }, SCHEMA, false, 'companies')).toEqual({
      name: 'Marco F.',
    });
  });

  it('writes a phone with its country code, and holds back one the CRM would refuse', () => {
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('it-IT');
    const stored = {
      ...PERSON,
      attributes: {
        ...PERSON.attributes,
        custom_fields: {
          ...PERSON.attributes.custom_fields,
          phone_number: [
            { id: '+393397440232', label: '+393397440232' },
            { id: '339 12', label: '339 12' },
          ],
        },
      },
    };
    const start = startForm('people', stored, SCHEMA);
    // A stored number shown with its spaces, and a refused one left alone, change nothing.
    const shown = {
      ...start,
      fields: { ...start.fields, phone_number: ['+39 339 744 0232', '339 12'] },
    };
    expect(isNoop(formWrite(start, shown, SCHEMA, false, 'people'))).toBe(true);
    const added = {
      ...start,
      fields: { ...start.fields, phone_number: ['+393397440232', '339 12', ' 0141 123456 '] },
    };
    const write = formWrite(start, added, SCHEMA, false, 'people');
    expect(write).toEqual({
      custom_fields: { phone_number: ['+393397440232', '339 12', '+390141123456'] },
    });
    expect(unwritablePhones(write, SCHEMA)).toBe(true);
    const fixed = {
      ...start,
      fields: { ...start.fields, phone_number: ['339 744 0232', '0141 123456'] },
    };
    const repaired = formWrite(start, fixed, SCHEMA, false, 'people');
    expect(repaired).toEqual({
      custom_fields: { phone_number: ['+393397440232', '+390141123456'] },
    });
    expect(unwritablePhones(repaired, SCHEMA)).toBe(false);
    expect(unwritablePhones({ custom_fields: { emails: ['x'] } }, SCHEMA)).toBe(false);
  });

  it('creates a record with its name and the fields given, never the empty ones', () => {
    const blank = startForm('people', undefined, SCHEMA);
    const filled = { ...blank, name: ' Laura ', fields: { ...blank.fields, job_title: 'CFO' } };
    expect(formWrite(blank, filled, SCHEMA, true, 'people')).toEqual({
      name: 'Laura',
      custom_fields: { job_title: 'CFO' },
    });
  });

  it('creates a record with the company it starts with, as from a company’s panel', () => {
    const blank = startForm('people', undefined, SCHEMA);
    const preset = { ...blank, company: { id: 'c-1', name: 'Officine' } };
    expect(formWrite(preset, { ...preset, name: 'Laura' }, SCHEMA, true, 'people')).toEqual({
      name: 'Laura',
      company_id: 'c-1',
    });
  });

  it("writes a deal's company and contact by their ids, only when they change", () => {
    const start = startForm(
      'opportunities',
      { ...PERSON, contact: { id: 'p-1', name: 'Laura' } },
      SCHEMA,
    );
    const relinked = { ...start, contact: { id: 'p-2', name: 'Paolo' } };
    expect(formWrite(start, relinked, SCHEMA, false, 'opportunities')).toEqual({
      contact_id: 'p-2',
    });
    // A person's form takes no contact: a stray one in the form is never written.
    expect(isNoop(formWrite(start, relinked, SCHEMA, false, 'people'))).toBe(true);
    const blank = startForm('people', undefined, SCHEMA);
    const deal = { ...blank, name: 'Rinnovo', company: { id: 'c-1', name: 'Officine' } };
    expect(formWrite(blank, deal, SCHEMA, true, 'opportunities')).toEqual({
      name: 'Rinnovo',
      company_id: 'c-1',
    });
  });

  it('names a note by its title, and clears a text emptied in the editor', () => {
    const note: CRMRecord = {
      id: 'n-1',
      attributes: {
        name: '',
        title: 'Chiamata',
        created_at: '2026-12-05T20:09:53.000000Z',
        updated_at: '2026-12-05T20:09:53.000000Z',
        custom_fields: { body: '<p>Richiamare lunedì</p>' },
      },
    };
    const start = startForm('notes', note, NOTE_SCHEMA);
    expect(start.name).toBe('Chiamata');
    expect(start.fields.body).toBe('<p>Richiamare lunedì</p>');
    const listed = { ...start, fields: { body: '<ul><li><p>Preventivo</p></li></ul><p></p>' } };
    expect(formWrite(start, listed, NOTE_SCHEMA, false, 'notes')).toEqual({
      custom_fields: { body: '<ul><li><p>Preventivo</p></li></ul>' },
    });
    const emptied = { ...start, name: 'Chiamata fatta', fields: { body: '<p></p>' } };
    expect(formWrite(start, emptied, NOTE_SCHEMA, false, 'notes')).toEqual({
      title: 'Chiamata fatta',
      custom_fields: { body: null },
    });
    const blank = startForm('notes', undefined, NOTE_SCHEMA);
    const withFile = startForm(
      'notes',
      {
        ...note,
        attributes: {
          ...note.attributes,
          custom_fields: { body: '<p><a href="/api/crm/media/f-1">a.pdf</a></p>' },
        },
      },
      NOTE_SCHEMA,
    );
    expect(withFile.fields.body).toBe(
      `<p><a href="${window.location.origin}/api/crm/media/f-1">a.pdf</a></p>`,
    );
    expect(
      formWrite(
        blank,
        { ...blank, name: 'Nota', fields: { body: '<p> </p>' } },
        NOTE_SCHEMA,
        true,
        'notes',
      ),
    ).toEqual({ title: 'Nota' });
  });

  it("edits a task's due date-time as the day it names", () => {
    const task: CRMRecord = {
      id: 't-1',
      attributes: {
        name: '',
        title: 'Richiamare',
        created_at: '2026-12-05T20:09:53.000000Z',
        updated_at: '2026-12-05T20:09:53.000000Z',
        custom_fields: { due_date: '2026-12-11T00:00:00.000000Z' },
      },
    };
    const start = startForm('tasks', task, TASK_SCHEMA);
    expect(start.fields.due_date).toBe('2026-12-11');
    expect(isNoop(formWrite(start, start, TASK_SCHEMA, false, 'tasks'))).toBe(true);
    const moved = { ...start, fields: { due_date: '2026-12-14' } };
    expect(formWrite(start, moved, TASK_SCHEMA, false, 'tasks')).toEqual({
      custom_fields: { due_date: '2026-12-14' },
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
    expect(listFilter({ ...NO_FILTERS, toggles: ['icp'] }, now)).toEqual({
      custom_fields: { icp: { $eq: true } },
    });
    expect(listFilter({ ...NO_FILTERS, activity: 'today', toggles: ['icp'] }, now)).toEqual({
      $and: [{ custom_fields: { icp: { $eq: true } } }, activityCondition('today', now)],
    });
  });

  it("offers each of the schema's yes/no fields as a filter", () => {
    expect(toggleFields(SCHEMA)).toEqual([['icp', 'ICP']]);
    expect(toggleFields(undefined)).toEqual([]);
  });
});

describe("a company's owner", () => {
  const company: CRMRecord = {
    id: 'c-1',
    attributes: {
      name: 'Cantine Dal Molin',
      created_at: '2026-12-06T08:00:00.000000Z',
      updated_at: '2026-12-06T08:00:00.000000Z',
      custom_fields: {},
    },
    accountOwner: { id: 'u-2', name: 'bruno@aura.test' },
  };
  const schema: CRMSchema = { custom_fields: {} };

  it('starts from the owner, and writes a change or a clearing as account_owner_id', () => {
    const start = startForm('companies', company, schema);
    expect(start.assignee).toBe('u-2');
    expect(formWrite(start, { ...start, assignee: 'u-me' }, schema, false, 'companies')).toEqual({
      account_owner_id: 'u-me',
    });
    expect(formWrite(start, { ...start, assignee: '' }, schema, false, 'companies')).toEqual({
      account_owner_id: null,
    });
    expect(isNoop(formWrite(start, start, schema, false, 'companies'))).toBe(true);
    const fresh = { ...startForm('companies', undefined, schema), name: 'Nuova', assignee: 'u-me' };
    expect(formWrite(fresh, fresh, schema, true, 'companies')).toEqual({
      name: 'Nuova',
      account_owner_id: 'u-me',
    });
  });
});

describe('tags', () => {
  const schema: CRMSchema = {
    custom_fields: {
      tags: {
        name: 'Etichette',
        type: 'multi-select',
        options: [
          { id: 't1', label: 'Fiera' },
          { id: 't2', label: 'Web' },
        ],
      },
    },
  };
  const tagged: CRMRecord = {
    id: 'p-2',
    attributes: {
      name: 'Giulia Rossetti',
      created_at: '2026-12-06T08:00:00.000000Z',
      updated_at: '2026-12-06T08:00:00.000000Z',
      custom_fields: { tags: [{ id: 't1', label: 'Fiera' }] },
    },
  };

  it('starts from the ids held, and writes the ids picked, none clearing them', () => {
    expect(fieldKind({ name: 'Etichette', type: 'multi-select' })).toBe('choices');
    const start = startForm('people', tagged, schema);
    expect(start.fields.tags).toEqual(['t1']);
    const more = { ...start, fields: { tags: ['t1', 't2'] } };
    expect(formWrite(start, more, schema, false, 'people')).toEqual({
      custom_fields: { tags: ['t1', 't2'] },
    });
    const none = { ...start, fields: { tags: [] } };
    expect(formWrite(start, none, schema, false, 'people')).toEqual({
      custom_fields: { tags: [] },
    });
    expect(isNoop(formWrite(start, start, schema, false, 'people'))).toBe(true);
    const fresh = startForm('people', undefined, schema);
    expect(formWrite(fresh, { ...fresh, name: 'Anna' }, schema, true, 'people')).toEqual({
      name: 'Anna',
    });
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
