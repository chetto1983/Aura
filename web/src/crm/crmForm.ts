import {
  fieldText,
  type CRMKind,
  type CRMFieldValue,
  type CRMOption,
  type CRMRecord,
  type CRMRelated,
  type CRMSchema,
  type CRMSchemaField,
  type CRMWrite,
} from './crmApi';
import { absoluteMediaLinks } from './crmMedia';
import { e164Phone, readablePhones } from './phone';
import { blankHtml } from '@/components/mailHtml';

/**
 * The record panel's form: what each schema field type is edited as, the values a record starts
 * from, and the write a save sends. Relaticle reads a list field (emails, phones, links,
 * domains) as `[{id, label}]` and writes it as a list of strings; a choice is read as
 * `{id, label}` and written by its id; a rich text is written as HTML and read back as HTML; a
 * date-time takes a day alone and stores its midnight UTC, as a date does (measured 2026-12-05 on
 * Relaticle 3.14.1). A phone is written in E.164 (phone.ts); one that is not a number is written as
 * typed, and unwritablePhones keeps it from being sent.
 */

export type FieldKind =
  'text' | 'rich' | 'list' | 'toggle' | 'number' | 'date' | 'select' | 'choices' | 'readonly';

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
  'date-time': 'date',
  'rich-editor': 'rich',
  select: 'select',
  radio: 'select',
  'multi-select': 'choices',
  'checkbox-list': 'choices',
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

/** A record a form links to, picked from the CRM and written as its id. */
export type Relation = 'company' | 'contact';

const RELATION_FIELD = { company: 'company_id', contact: 'contact_id' } as const;

/** The relations each entity's form picks, as its write tool takes them: a person's company; a
 * deal's company and contact person (Relaticle's create- and update-opportunity-tool). */
export const FORM_RELATIONS: Readonly<Record<CRMKind, readonly Relation[]>> = {
  people: ['company'],
  companies: [],
  opportunities: ['company', 'contact'],
  notes: [],
  tasks: [],
};

/** The attribute that names a record (Relaticle's V1 resources): a note and a task carry a
 * title. */
export const NAME_FIELD: Readonly<Record<CRMKind, 'name' | 'title'>> = {
  people: 'name',
  companies: 'name',
  opportunities: 'name',
  notes: 'title',
  tasks: 'title',
};

export interface CRMForm {
  readonly name: string;
  readonly company: CRMRelated | null;
  readonly contact: CRMRelated | null;
  /** The member a task is assigned to, or a company's owner; "" for nobody. The cockpit assigns
   * one person to a task, though Relaticle takes several. */
  readonly assignee: string;
  readonly fields: Readonly<Record<string, FormValue>>;
}

function labels(value: CRMFieldValue | undefined): string[] {
  return Array.isArray(value) ? (value as readonly CRMOption[]).map((item) => item.label) : [];
}

function startValue(field: CRMSchemaField, value: CRMFieldValue | undefined): FormValue {
  switch (fieldKind(field)) {
    case 'list':
      return field.type === 'phone'
        ? labels(value).map((entry) => readablePhones(entry))
        : labels(value);
    case 'toggle':
      return value === true;
    case 'date':
      return typeof value === 'string' ? value.slice(0, 10) : '';
    case 'select':
      return typeof value === 'object' && value !== null && 'id' in value ? value.id : '';
    case 'choices':
      return Array.isArray(value) ? (value as readonly CRMOption[]).map((item) => item.id) : [];
    case 'rich':
      return absoluteMediaLinks(fieldText(value));
    default:
      return fieldText(value);
  }
}

/** The form a record starts from; a new record's is empty. */
export function startForm(
  kind: CRMKind,
  record: CRMRecord | undefined,
  schema: CRMSchema | undefined,
): CRMForm {
  const fields: Record<string, FormValue> = {};
  for (const [code, field] of Object.entries(schema?.custom_fields ?? {})) {
    fields[code] = startValue(field, record?.attributes.custom_fields[code]);
  }
  return {
    name: record?.attributes[NAME_FIELD[kind]] ?? '',
    company: record?.company ?? null,
    contact: record?.contact ?? null,
    assignee: (kind === 'companies' ? record?.accountOwner?.id : record?.assignees?.[0]?.id) ?? '',
    fields,
  };
}

/** A form value as Relaticle writes it; an emptied field is null, which clears it. */
function written(field: CRMSchemaField, value: FormValue): unknown {
  const kind = fieldKind(field);
  if (kind === 'list') {
    const entries = (value as readonly string[])
      .map((item) => item.trim())
      .filter((item) => item !== '');
    return field.type === 'phone' ? entries.map((entry) => e164Phone(entry) ?? entry) : entries;
  }
  if (kind === 'toggle') return value === true;
  if (kind === 'choices') return value;
  const text = typeof value === 'string' ? value.trim() : '';
  if (kind === 'rich') return richWritten(text);
  if (text === '') return null;
  return kind === 'number' ? Number(text) : text;
}

/** The editor ends a document on a list with an empty paragraph for the cursor: it is not part of
 * the text, and the CRM would store and show it. */
function richWritten(html: string): string | null {
  const trimmed = html.replace(/(<p><\/p>)+$/, '');
  return trimmed === '' || blankHtml(trimmed) ? null : trimmed;
}

function isEmpty(value: unknown): boolean {
  return value === null || value === false || (Array.isArray(value) && value.length === 0);
}

/** The write a save sends: on a new record every field and relation given, even one the form
 * started with (a person added from a company's panel), on an existing one only what differs from
 * where the form started. */
export function formWrite(
  start: CRMForm,
  form: CRMForm,
  schema: CRMSchema | undefined,
  isNew: boolean,
  kind: CRMKind,
): CRMWrite {
  const custom: Record<string, unknown> = {};
  for (const [code, field] of Object.entries(schema?.custom_fields ?? {})) {
    if (fieldKind(field) === 'readonly') continue;
    const value = written(field, form.fields[code] ?? '');
    const before = written(field, start.fields[code] ?? '');
    if (isNew ? !isEmpty(value) : JSON.stringify(value) !== JSON.stringify(before)) {
      custom[code] = value;
    }
  }
  const links: Partial<Record<(typeof RELATION_FIELD)[Relation], string>> = {};
  for (const relation of FORM_RELATIONS[kind]) {
    const id = form[relation]?.id;
    if (id !== undefined && (isNew || id !== start[relation]?.id))
      links[RELATION_FIELD[relation]] = id;
  }
  const name = form.name.trim();
  const assigned = form.assignee !== (isNew ? '' : start.assignee);
  const member = form.assignee === '' ? null : form.assignee;
  return {
    ...(isNew || name !== start.name ? { [NAME_FIELD[kind]]: name } : {}),
    ...links,
    ...(assigned && kind === 'tasks' ? { assignee_ids: member === null ? [] : [member] } : {}),
    ...(assigned && kind === 'companies' ? { account_owner_id: member } : {}),
    ...(Object.keys(custom).length > 0 ? { custom_fields: custom } : {}),
  };
}

/** Whether the write carries a phone that is not a number: Relaticle would refuse the whole save. */
export function unwritablePhones(write: CRMWrite, schema: CRMSchema | undefined): boolean {
  return Object.entries(write.custom_fields ?? {}).some(
    ([code, value]) =>
      schema?.custom_fields[code]?.type === 'phone' &&
      Array.isArray(value) &&
      (value as readonly string[]).some((entry) => e164Phone(entry) !== entry),
  );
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
