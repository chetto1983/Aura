import type { TFunction } from 'i18next';
import type { CRMEntity, CRMSchema, CRMSchemaField, CRMWrite } from '../crmApi';
import { fieldKind } from '../crmForm';
import { e164Phone } from '../phone';
import { spaced } from './nameLookup';

/**
 * An import's file: read with papaparse (delimiter guessed, `;` from Italian Excel included),
 * its columns mapped onto the CRM's fields, each row turned into the write Relaticle takes, or
 * into the problems that keep it from being sent. The upsert matches a person on their email
 * and a company on its domain (spec §8): the first value of that field is the row's match.
 */

export const IMPORT_MAX_ROWS = 1000;
export const IMPORT_MAX_BYTES = 5 * 1024 * 1024;

/** The lists with an import. */
export const IMPORTABLE: ReadonlySet<CRMEntity> = new Set(['people', 'companies']);

/** The field each entity's upsert matches on (the table's MatchField). */
export const MATCH_FIELD: Readonly<Partial<Record<CRMEntity, string>>> = {
  people: 'emails',
  companies: 'domains',
};

export interface ParsedCSV {
  readonly headers: readonly string[];
  readonly rows: readonly (readonly string[])[];
  /** Rows past IMPORT_MAX_ROWS, left out. */
  readonly dropped: number;
}

/** papaparse is loaded only when a file is chosen: most visits to the CRM import nothing. */
export async function parseCSV(text: string): Promise<ParsedCSV> {
  const { default: Papa } = await import('papaparse');
  const parsed = Papa.parse<string[]>(text.replace(/^﻿/, ''), { skipEmptyLines: 'greedy' });
  const [head = [], ...body] = parsed.data;
  return {
    headers: head.map((header) => header.trim()),
    rows: body.slice(0, IMPORT_MAX_ROWS),
    dropped: Math.max(0, body.length - IMPORT_MAX_ROWS),
  };
}

/** A column's target: the record's name, a person's company, a custom field's code, or '' when
 * it is not imported. */
export type Mapping = readonly string[];
export const NAME_TARGET = 'name';
export const COMPANY_TARGET = 'company';

const NAME_WORDS = ['nome', 'name', 'nome completo', 'full name'];
/** A company's name column; in a people file the same header names the person's company. */
const COMPANY_NAME_WORDS = [
  'ragione sociale',
  'azienda',
  'company',
  'societa',
  'organizzazione',
  'organization',
  'company name',
];

/** Words a column header uses for a field of each type, beyond the field's own code and label. */
const TYPE_WORDS: Readonly<Record<string, readonly string[]>> = {
  email: ['email', 'e mail', 'mail', 'posta elettronica', 'indirizzo email'],
  phone: ['telefono', 'phone', 'cellulare', 'tel', 'mobile', 'numero di telefono'],
  domain: ['dominio', 'domini', 'sito', 'sito web', 'website', 'web', 'domain'],
  link: ['linkedin', 'profilo linkedin'],
};

/** Words for the fields Relaticle seeds, by code (the Italian workspace names job_title "Qualifica"). */
const CODE_WORDS: Readonly<Record<string, readonly string[]>> = {
  job_title: ['ruolo', 'posizione', 'mansione', 'titolo', 'job title', 'title'],
};

function normal(text: string): string {
  return text
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, ' ')
    .trim();
}

/** Fields a column may be mapped to: the name and every custom field the CRM can write. */
export function importTargets(schema: CRMSchema | undefined): [string, CRMSchemaField][] {
  return Object.entries(schema?.custom_fields ?? {}).filter(
    ([, field]) => fieldKind(field) !== 'readonly',
  );
}

/** Maps each header to the target it names, the first header winning a target. */
export function autoMap(
  headers: readonly string[],
  entity: CRMEntity,
  schema: CRMSchema | undefined,
): Mapping {
  const words = new Map<string, string>();
  for (const [code, field] of importTargets(schema)) {
    for (const word of [
      code,
      field.name,
      ...(CODE_WORDS[code] ?? []),
      ...(TYPE_WORDS[field.type] ?? []),
    ]) {
      if (!words.has(normal(word))) words.set(normal(word), code);
    }
  }
  for (const word of NAME_WORDS) words.set(normal(word), NAME_TARGET);
  for (const word of COMPANY_NAME_WORDS) {
    words.set(normal(word), entity === 'companies' ? NAME_TARGET : COMPANY_TARGET);
  }
  const taken = new Set<string>();
  return headers.map((header) => {
    const target = words.get(normal(header)) ?? '';
    if (target === '' || taken.has(target)) return '';
    taken.add(target);
    return target;
  });
}

export type Problem =
  | { readonly kind: 'name' }
  | { readonly kind: 'value'; readonly field: string; readonly value: string };

export interface ImportRow {
  /** The line in the file, the header being line 1. */
  readonly line: number;
  readonly cells: readonly string[];
  readonly name: string;
  /** The value the upsert matches on; '' creates the record instead. */
  readonly match: string;
  /** A person's company as the file names it, by domain or by name; '' links none. */
  readonly company: string;
  readonly write: CRMWrite;
  readonly problems: readonly Problem[];
}

const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
const YES = /^(si|sì|yes|true|vero|x|1)$/i;
const NO = /^(no|false|falso|0)$/i;
const IT_NUMBER = /^-?\d{1,3}(\.\d{3})+(,\d+)?$|^-?\d+,\d+$/;
const PLAIN_NUMBER = /^-?\d+(\.\d+)?$/;
const DMY = /^(\d{1,2})\/(\d{1,2})\/(\d{4})$/;
const YMD = /^\d{4}-\d{2}-\d{2}$/;

/** A cell as the field's write takes it, or undefined when the cell cannot be one. */
export function cellValue(field: CRMSchemaField, cell: string): unknown {
  switch (fieldKind(field)) {
    case 'list': {
      const entries = [...new Set(cell.split(/[;,\n]/).map((entry) => entry.trim()))].filter(
        (entry) => entry !== '',
      );
      if (field.type === 'email')
        return entries.every((entry) => EMAIL.test(entry)) ? entries : undefined;
      if (field.type !== 'phone') return entries;
      const phones = entries.map((entry) => e164Phone(entry));
      return phones.every((phone) => phone !== null) ? [...new Set(phones)] : undefined;
    }
    case 'toggle':
      return YES.test(cell) ? true : NO.test(cell) ? false : undefined;
    case 'number': {
      if (IT_NUMBER.test(cell)) return Number(cell.replace(/\./g, '').replace(',', '.'));
      return PLAIN_NUMBER.test(cell) ? Number(cell) : undefined;
    }
    case 'date': {
      if (YMD.test(cell)) return cell;
      const dmy = DMY.exec(cell);
      if (dmy === null) return undefined;
      const [, day = '', month = '', year = ''] = dmy;
      return `${year}-${month.padStart(2, '0')}-${day.padStart(2, '0')}`;
    }
    case 'select':
      return field.options?.find(
        (option) =>
          option.id.toLowerCase() === cell.toLowerCase() ||
          option.label.toLowerCase() === cell.toLowerCase(),
      )?.id;
    default:
      return cell;
  }
}

/** The rows of the file as writes. An empty cell is not sent, so a re-import keeps a value the
 * file lacks. */
export function importRows(
  csv: ParsedCSV,
  mapping: Mapping,
  entity: CRMEntity,
  schema: CRMSchema | undefined,
): ImportRow[] {
  const fields = schema?.custom_fields ?? {};
  const matchField = MATCH_FIELD[entity] ?? '';
  return csv.rows.map((cells, index) => {
    let name = '';
    let company = '';
    const customFields: Record<string, unknown> = {};
    const problems: Problem[] = [];
    mapping.forEach((target, column) => {
      const cell = (cells[column] ?? '').trim();
      if (target === '' || cell === '') return;
      if (target === NAME_TARGET) {
        // As a person types it: the namesake lookup finds a name with its spaces collapsed.
        name = spaced(cell);
        return;
      }
      if (target === COMPANY_TARGET) {
        company = cell;
        return;
      }
      const field = fields[target];
      if (field === undefined) return;
      const value = cellValue(field, cell);
      if (value === undefined) problems.push({ kind: 'value', field: field.name, value: cell });
      else customFields[target] = value;
    });
    if (name === '') problems.unshift({ kind: 'name' });
    const matchValues = customFields[matchField];
    const match = Array.isArray(matchValues) ? String(matchValues[0] ?? '') : '';
    const write: CRMWrite =
      Object.keys(customFields).length > 0 ? { name, custom_fields: customFields } : { name };
    return { line: index + 2, cells, name, match, company, write, problems };
  });
}

/** What keeps a row from being imported, in words. */
export function problemText(problems: readonly Problem[], t: TFunction): string {
  return problems
    .map((problem) =>
      problem.kind === 'name'
        ? t('crm.import.problemName')
        : t('crm.import.problemValue', { field: problem.field, value: problem.value }),
    )
    .join('; ');
}
