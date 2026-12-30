import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import type { TFunction } from 'i18next';
import type { CRMSchema } from '../crmApi';
import {
  autoMap,
  cellValue,
  COMPANY_TARGET,
  IMPORT_MAX_ROWS,
  importRows,
  type ImportRow,
  NAME_TARGET,
  parseCSV,
  problemText,
} from './csvImport';

// The people schema as Relaticle 3.14.1's seeded Italian workspace answers it (2026-12-05), plus a
// field of each kind the import converts.
const PEOPLE: CRMSchema = {
  custom_fields: {
    emails: { name: 'Email', type: 'email' },
    phone_number: { name: 'Telefono', type: 'phone' },
    job_title: { name: 'Qualifica', type: 'text' },
    linkedin: { name: 'LinkedIn', type: 'link' },
    vip: { name: 'VIP', type: 'toggle' },
    budget: { name: 'Budget', type: 'currency' },
    since: { name: 'Cliente dal', type: 'date' },
    source: {
      name: 'Origine',
      type: 'select',
      options: [
        { id: 'fiera', label: 'Fiera' },
        { id: 'web', label: 'Sito web' },
      ],
    },
    score: { name: 'Punteggio', type: 'formula' },
  },
};

describe('reading the file', () => {
  it('reads Italian Excel, a BOM and semicolons, and comma files alike', async () => {
    const it = await parseCSV('﻿Nome;Email\r\nMarco Ferraris;m@f.it\r\n\r\n');
    expect(it).toEqual({
      headers: ['Nome', 'Email'],
      rows: [['Marco Ferraris', 'm@f.it']],
      dropped: 0,
    });
    const en = await parseCSV('Name,Email\n"Rossi, Laura",l@r.it\n');
    expect(en.rows).toEqual([['Rossi, Laura', 'l@r.it']]);
  });

  it('keeps the first rows up to its bound and says how many it left out', async () => {
    const body = Array.from(
      { length: IMPORT_MAX_ROWS + 3 },
      (_, i) => `P${String(i)},p${String(i)}@x.it`,
    );
    const csv = await parseCSV(['Nome,Email', ...body].join('\n'));
    expect(csv.rows).toHaveLength(IMPORT_MAX_ROWS);
    expect(csv.dropped).toBe(3);
  });
});

describe('mapping the columns', () => {
  it('maps Italian and English headers onto the name and the fields, each once', () => {
    const headers = [
      'Nome',
      'E-mail',
      'Cellulare',
      'Ruolo',
      'Qualifica',
      'Azienda',
      'LinkedIn',
      'Note',
    ];
    expect(autoMap(headers, 'people', PEOPLE)).toEqual([
      NAME_TARGET,
      'emails',
      'phone_number',
      'job_title',
      // Qualifica names the same field, already taken by Ruolo.
      '',
      // In a people file, the company column links the person to their company.
      COMPANY_TARGET,
      'linkedin',
      '',
    ]);
    expect(
      autoMap(['Ragione sociale', 'Sito web'], 'companies', {
        custom_fields: { domains: { name: 'Domini', type: 'domain' } },
      }),
    ).toEqual([NAME_TARGET, 'domains']);
    // A second "Name" column is left for the person to map.
    expect(autoMap(['Name', 'Nome'], 'people', PEOPLE)).toEqual([NAME_TARGET, '']);
    expect(autoMap(['Punteggio'], 'people', PEOPLE)).toEqual(['']);
  });

  it("carries a person's company as the file names it", async () => {
    const csv = await parseCSV('Nome;Organizzazione\nMarco;Officine Ferraris\nLaura;\n');
    const rows = importRows(csv, autoMap(csv.headers, 'people', PEOPLE), 'people', PEOPLE);
    expect(rows.map((row) => row.company)).toEqual(['Officine Ferraris', '']);
    expect(rows[0]?.write).toEqual({ name: 'Marco' });
  });

  it('collapses the spaces inside a name, as the namesake lookup searches it', async () => {
    const csv = await parseCSV('Nome;Email\n  Ada   Rossi ;\n');
    const [ada] = importRows(csv, autoMap(csv.headers, 'people', PEOPLE), 'people', PEOPLE);
    expect(ada?.name).toBe('Ada Rossi');
    expect(ada?.write).toEqual({ name: 'Ada Rossi' });
  });
});

describe('the values', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  const field = (code: string) => {
    const found = PEOPLE.custom_fields[code];
    if (found === undefined) throw new Error(code);
    return found;
  };

  it('splits a list cell, refuses a malformed email, and writes a phone as the CRM takes it', () => {
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('en-US');
    expect(cellValue(field('emails'), 'a@b.it; c@d.it, a@b.it')).toEqual(['a@b.it', 'c@d.it']);
    expect(cellValue(field('emails'), 'not an email')).toBeUndefined();
    // A number without its country code is Italian (W61), whatever the browser.
    expect(cellValue(field('phone_number'), '+39 011 555 0123; 339 744 0232')).toEqual([
      '+390115550123',
      '+393397440232',
    ]);
    expect(cellValue(field('phone_number'), '+39 011 555 0123; 011 5550123')).toEqual([
      '+390115550123',
    ]);
    expect(cellValue(field('phone_number'), '+39 011 555 0123; centralino')).toBeUndefined();
    expect(cellValue(field('phone_number'), '3248682055; 02/765/43/21')).toEqual([
      '+393248682055',
      '+39027654321',
    ]);
    expect(cellValue(field('phone_number'), '02 7654321/8')).toBeUndefined();
    expect(cellValue(field('phone_number'), '33 1 42 68 53 00')).toBeUndefined();
    // Where a cell differs from the service's one number: it is a list, split at a comma or a
    // semicolon, so an extension set off by one is read as an entry of its own, and refused.
    expect(cellValue(field('phone_number'), '02 7654321, int. 12')).toBeUndefined();
    expect(cellValue(field('phone_number'), '02 7654321 int. 12')).toEqual(['+39027654321;ext=12']);
  });

  it('reads yes and no, Italian and plain numbers, Italian and ISO dates, a choice by its label', () => {
    expect(cellValue(field('vip'), 'Sì')).toBe(true);
    expect(cellValue(field('vip'), 'no')).toBe(false);
    expect(cellValue(field('vip'), 'forse')).toBeUndefined();
    expect(cellValue(field('budget'), '185.000,50')).toBe(185000.5);
    expect(cellValue(field('budget'), '9400')).toBe(9400);
    expect(cellValue(field('budget'), '12,5')).toBe(12.5);
    expect(cellValue(field('budget'), 'tanti')).toBeUndefined();
    expect(cellValue(field('since'), '5/1/2026')).toBe('2026-01-05');
    expect(cellValue(field('since'), '2026-12-22')).toBe('2026-12-22');
    expect(cellValue(field('since'), 'ieri')).toBeUndefined();
    expect(cellValue(field('source'), 'sito WEB')).toBe('web');
    expect(cellValue(field('source'), 'fiera')).toBe('fiera');
    expect(cellValue(field('source'), 'Passaparola')).toBeUndefined();
  });
});

describe('the rows', () => {
  let rows: ImportRow[] = [];
  beforeAll(async () => {
    const csv = await parseCSV(
      [
        'Nome;Email;Qualifica;VIP',
        'Marco Ferraris;m.ferraris@ferraris-om.it;CFO;sì',
        ';senza@nome.it;;',
        'Laura Bianchi;;;forse',
        'Paolo Neri;;;',
      ].join('\n'),
    );
    rows = importRows(csv, autoMap(csv.headers, 'people', PEOPLE), 'people', PEOPLE);
  });

  it('turns a row into its write, matched on its first email', () => {
    expect(rows[0]).toMatchObject({
      line: 2,
      name: 'Marco Ferraris',
      match: 'm.ferraris@ferraris-om.it',
      write: {
        name: 'Marco Ferraris',
        custom_fields: { emails: ['m.ferraris@ferraris-om.it'], job_title: 'CFO', vip: true },
      },
      problems: [],
    });
  });

  it('leaves an empty cell out, so a re-import keeps what the file lacks', () => {
    expect(rows[3]).toMatchObject({ match: '', write: { name: 'Paolo Neri' }, problems: [] });
    expect(rows[3]?.write).not.toHaveProperty('custom_fields');
  });

  it('names what keeps a row from being sent', () => {
    const t = ((key: string, options?: Record<string, unknown>) =>
      options === undefined ? key : `${key} ${JSON.stringify(options)}`) as unknown as TFunction;
    expect(rows[1]?.problems).toEqual([{ kind: 'name' }]);
    expect(rows[2]?.problems).toEqual([{ kind: 'value', field: 'VIP', value: 'forse' }]);
    expect(problemText([{ kind: 'name' }, ...(rows[2]?.problems ?? [])], t)).toBe(
      'crm.import.problemName; crm.import.problemValue {"field":"VIP","value":"forse"}',
    );
  });
});
