import {
  fieldText,
  type CRMFieldValue,
  type CRMOption,
  type CRMRecord,
  type CRMRelated,
  type CRMSchema,
  type CRMSchemaField,
  type CRMWrite,
} from './crmApi';

/**
 * The record panel's form: what each schema field type is edited as, the values a record starts
 * from, and the write a save sends. Relaticle reads a list field (emails, phones, links,
 * domains) as `[{id, label}]` and writes it as a list of strings; a choice is read as
 * `{id, label}` and written by its id (measured 2026-12-05 on Relaticle 3.14.1).
 */

export type FieldKind = 'text' | 'list' | 'toggle' | 'number' | 'date' | 'select' | 'readonly';

const KINDS: Readonly<Record<string, FieldKind>> = {
  text: 'text',
  textarea: 'text',
  email: 'list',
  phone: 'list',
  link: 'list',
  domain: 'list',
  toggle: 'toggle',
  checkbox: 'toggle',
  number: 'number',
  currency: 'number',
  date: 'date',
  select: 'select',
  radio: 'select',
};

export function fieldKind(field: CRMSchemaField): FieldKind {
  return KINDS[field.type] ?? 'readonly';
}

/** The input type a list field's entries take, so a phone keyboard opens for a phone. */
export function listInputType(field: CRMSchemaField): 'email' | 'tel' | 'url' | 'text' {
  if (field.type === 'email') return 'email';
  if (field.type === 'phone') return 'tel';
  return field.type === 'link' ? 'url' : 'text';
}

export type FormValue = string | readonly string[] | boolean;

export interface CRMForm {
  readonly name: string;
  readonly company: CRMRelated | null;
  readonly fields: Readonly<Record<string, FormValue>>;
}

function labels(value: CRMFieldValue | undefined): string[] {
  return Array.isArray(value) ? (value as readonly CRMOption[]).map((item) => item.label) : [];
}

function startValue(kind: FieldKind, value: CRMFieldValue | undefined): FormValue {
  switch (kind) {
    case 'list':
      return labels(value);
    case 'toggle':
      return value === true;
    case 'date':
      return typeof value === 'string' ? value.slice(0, 10) : '';
    case 'select':
      return typeof value === 'object' && value !== null && 'id' in value ? value.id : '';
    default:
      return fieldText(value);
  }
}

/** The form a record starts from; a new record's is empty. */
export function startForm(record: CRMRecord | undefined, schema: CRMSchema | undefined): CRMForm {
  const fields: Record<string, FormValue> = {};
  for (const [code, field] of Object.entries(schema?.custom_fields ?? {})) {
    fields[code] = startValue(fieldKind(field), record?.attributes.custom_fields[code]);
  }
  return {
    name: record?.attributes.name ?? '',
    company: record?.company ?? null,
    fields,
  };
}

/** A form value as Relaticle writes it; an emptied field is null, which clears it. */
function written(kind: FieldKind, value: FormValue): unknown {
  if (kind === 'list') {
    return (value as readonly string[]).map((item) => item.trim()).filter((item) => item !== '');
  }
  if (kind === 'toggle') return value === true;
  const text = typeof value === 'string' ? value.trim() : '';
  if (text === '') return null;
  return kind === 'number' ? Number(text) : text;
}

function isEmpty(value: unknown): boolean {
  return value === null || value === false || (Array.isArray(value) && value.length === 0);
}

/** The write a save sends: on a new record every field given, on an existing one only the fields
 * that differ from where the form started. */
export function formWrite(
  start: CRMForm,
  form: CRMForm,
  schema: CRMSchema | undefined,
  isNew: boolean,
  withCompany: boolean,
): CRMWrite {
  const custom: Record<string, unknown> = {};
  for (const [code, field] of Object.entries(schema?.custom_fields ?? {})) {
    const kind = fieldKind(field);
    if (kind === 'readonly') continue;
    const value = written(kind, form.fields[code] ?? '');
    const before = written(kind, start.fields[code] ?? '');
    if (isNew ? !isEmpty(value) : JSON.stringify(value) !== JSON.stringify(before)) {
      custom[code] = value;
    }
  }
  const name = form.name.trim();
  const company = form.company?.id;
  return {
    ...(isNew || name !== start.name ? { name } : {}),
    ...(withCompany && company !== undefined && company !== start.company?.id
      ? { company_id: company }
      : {}),
    ...(Object.keys(custom).length > 0 ? { custom_fields: custom } : {}),
  };
}

export function isNoop(write: CRMWrite): boolean {
  return Object.keys(write).length === 0;
}

/** Where a list field's entry leads: a mail, a call, a page. Only an http(s) link is a link;
 * anything else the CRM holds stays text. */
export function entryHref(field: CRMSchemaField, entry: string): string | null {
  switch (field.type) {
    case 'email':
      return `mailto:${entry}`;
    case 'phone':
      return `tel:${entry}`;
    case 'domain':
      return /^[a-z0-9.-]+\.[a-z]{2,}$/i.test(entry) ? `https://${entry}` : null;
    case 'link':
      return /^https?:\/\//i.test(entry) ? entry : null;
    default:
      return null;
  }
}
