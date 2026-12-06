import { crmBase, type CRMEntity } from '../crmApi';
import { getJSON, sendJSON } from '@/api/json';

/** "Impostazioni CRM": the pipeline's stages and each entity's custom fields, read and changed
 * through Relaticle's own actions. Only an Aura administrator, Relaticle's Admin, may change them;
 * anyone else gets `crm_forbidden`. */

/** A pipeline stage as the stage settings read it: Relaticle's option, with its live deals. */
export interface CRMStage {
  readonly id: string;
  readonly name: string;
  readonly color: string | null;
  readonly deals: number;
}

/** The whole new list of stages, for Relaticle's SetCustomFieldOptions: an existing stage carries
 * its id and the name it was read with, `removed` the ids left out, `replacements` where a removed
 * stage's deals move. */
export interface CRMStageChange {
  readonly options: readonly {
    readonly id?: string;
    readonly name: string;
    readonly was?: string;
  }[];
  readonly removed: readonly string[];
  readonly replacements: Readonly<Record<string, string>>;
}

interface CRMStagesAnswer {
  readonly data: { readonly stages: readonly CRMStage[] };
}

const STAGES_URL = `${crmBase}/settings/stages`;

export async function fetchCRMStages(): Promise<readonly CRMStage[]> {
  return (await getJSON<CRMStagesAnswer>(STAGES_URL)).data.stages;
}

export async function saveCRMStages(change: CRMStageChange): Promise<readonly CRMStage[]> {
  return (await sendJSON<CRMStagesAnswer>('PUT', STAGES_URL, change)).data.stages;
}

/** A custom field, hidden ones included. A system field keeps its name and stays shown. */
export interface CRMField {
  readonly id: string;
  readonly code: string;
  readonly name: string;
  readonly type: string;
  readonly active: boolean;
  readonly system: boolean;
}

/** The types a new field takes, each one the record panel edits. */
export const NEW_FIELD_TYPES = ['text', 'number', 'date', 'select'] as const;
export type CRMNewFieldType = (typeof NEW_FIELD_TYPES)[number];

export interface CRMNewField {
  readonly name: string;
  readonly type: CRMNewFieldType;
  readonly options?: readonly string[];
}

export interface CRMFieldChange {
  readonly name?: string;
  readonly active?: boolean;
}

function fieldsURL(entity: CRMEntity): string {
  return `${crmBase}/settings/fields/${entity}`;
}

export async function fetchCRMFields(entity: CRMEntity): Promise<readonly CRMField[]> {
  return (
    await getJSON<{ readonly data: { readonly fields: readonly CRMField[] } }>(fieldsURL(entity))
  ).data.fields;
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
