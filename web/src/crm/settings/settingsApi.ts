import { crmBase, type CRMEntity } from '../crmApi';
import { getJSON, sendJSON } from '@/api/json';

/** "Impostazioni CRM": each entity's custom fields and a choice field's options, the stages among
 * them, read and changed through Relaticle's own actions. Only an Aura administrator, Relaticle's Admin, may change them;
 * anyone else gets `crm_forbidden`. */

/** A choice field's option as the option settings read it: Relaticle's option, with the live
 * records that hold it. The pipeline's stages are the deals' `stage` field's options. */
export interface CRMOption {
  readonly id: string;
  readonly name: string;
  readonly color: string | null;
  readonly description: string | null;
  readonly records: number;
}

/** The whole new list of options, for Relaticle's SetCustomFieldOptions: an existing option
 * carries its id and the name it was read with, `color` a colour it takes (left out, it keeps its
 * own), `description` the text that explains it (left out, it keeps its own; empty, it has none),
 * `removed` the ids left out, `replacements` where a removed option's records move. */
export interface CRMOptionChange {
  readonly options: readonly {
    readonly id?: string;
    readonly name: string;
    readonly was?: string;
    readonly color?: string;
    readonly description?: string;
  }[];
  readonly removed: readonly string[];
  readonly replacements: Readonly<Record<string, string>>;
}

/** A field's options, and whether it shows their colours: a colour sent turns them on. */
export interface CRMOptions {
  readonly colors: boolean;
  /** An encrypted field's option names are ciphertext: Relaticle refuses a description on them. */
  readonly encrypted: boolean;
  readonly options: readonly CRMOption[];
}

/** Where an options editor reads and saves its list. */
export interface CRMOptionsSource {
  readonly key: readonly unknown[];
  readonly fetch: () => Promise<CRMOptions>;
  readonly save: (change: CRMOptionChange) => Promise<CRMOptions>;
}

function optionsSource(key: readonly unknown[], url: string): CRMOptionsSource {
  return {
    key,
    fetch: async () => (await getJSON<{ readonly data: CRMOptions }>(url)).data,
    save: async (change) =>
      (await sendJSON<{ readonly data: CRMOptions }>('PUT', url, change)).data,
  };
}

export const stagesSource = optionsSource(
  ['crm', 'settings', 'stages'],
  `${crmBase}/settings/stages`,
);

/** A choice field's options, any of the three entities'. */
export function fieldOptionsSource(entity: CRMEntity, id: string): CRMOptionsSource {
  return optionsSource(
    ['crm', 'settings', 'options', entity, id],
    `${fieldsURL(entity)}/${encodeURIComponent(id)}/options`,
  );
}

/** A custom field, hidden ones included. A system field keeps its name and stays shown. */
export interface CRMField {
  readonly id: string;
  readonly code: string;
  readonly name: string;
  readonly type: string;
  readonly active: boolean;
  readonly system: boolean;
  /** A currency field's ISO code: its own, else the workspace's default (Relaticle's reading). */
  readonly currency: string | null;
}

/** A currency a currency field may take: Relaticle's CurrencyProvider, named in its locale. */
export interface CRMCurrency {
  readonly code: string;
  readonly name: string;
}

export interface CRMFieldList {
  readonly fields: readonly CRMField[];
  readonly currencies: readonly CRMCurrency[];
}

/** The types a new field takes, each one the record panel edits; a multi-select is a set of
 * tags. */
export const NEW_FIELD_TYPES = ['text', 'number', 'date', 'select', 'multi-select'] as const;
export type CRMNewFieldType = (typeof NEW_FIELD_TYPES)[number];

/** The types whose options the administrator edits: Relaticle's CreateCustomField::CHOICE_TYPES. */
export const CHOICE_FIELD_TYPES: readonly string[] = [
  'select',
  'multi-select',
  'radio',
  'checkbox-list',
  'toggle-buttons',
];

export interface CRMNewField {
  readonly name: string;
  readonly type: CRMNewFieldType;
  readonly options?: readonly string[];
}

export interface CRMFieldChange {
  readonly name?: string;
  readonly active?: boolean;
  readonly currency?: string;
}

function fieldsURL(entity: CRMEntity): string {
  return `${crmBase}/settings/fields/${entity}`;
}

export async function fetchCRMFields(entity: CRMEntity): Promise<CRMFieldList> {
  return (await getJSON<{ readonly data: CRMFieldList }>(fieldsURL(entity))).data;
}

export async function createCRMField(entity: CRMEntity, field: CRMNewField): Promise<CRMField> {
  return (await sendJSON<{ readonly data: CRMField }>('POST', fieldsURL(entity), field)).data;
}

export async function updateCRMField(
  entity: CRMEntity,
  id: string,
  change: CRMFieldChange,
): Promise<CRMField> {
  return (
    await sendJSON<{ readonly data: CRMField }>(
      'PATCH',
      `${fieldsURL(entity)}/${encodeURIComponent(id)}`,
      change,
    )
  ).data;
}

/** Deletes a field with its choices and every record's value. Relaticle refuses a system field,
 * and a shown one that records still hold a value for. */
export async function deleteCRMField(entity: CRMEntity, id: string): Promise<void> {
  await sendJSON<undefined>('DELETE', `${fieldsURL(entity)}/${encodeURIComponent(id)}`);
}
