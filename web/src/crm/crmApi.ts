import { getJSON } from '@/api/json';

/**
 * The team CRM as the cockpit reads it (internal/agui/crm_api.go): Relaticle's own records,
 * unchanged, through one fixed tool per entity and verb. Nothing here names a tool.
 */
export const crmBase = '/api/crm';

export type CRMEntity = 'people' | 'companies' | 'opportunities';

export interface CRMOption {
  readonly id: string;
  readonly label: string;
}

/** A custom field's value as Relaticle returns it: a scalar, a choice, or a list of choices
 * (emails, domains, phone numbers). */
export type CRMFieldValue = string | number | boolean | null | CRMOption | readonly CRMOption[];

export interface CRMRelated {
  readonly id: string;
  readonly name: string;
}

export interface CRMAttributes {
  readonly name: string;
  readonly company_id?: string | null;
  readonly contact_id?: string | null;
  readonly created_at: string;
  readonly updated_at: string;
  readonly custom_fields: Readonly<Record<string, CRMFieldValue>>;
  readonly people_count?: number;
  readonly opportunities_count?: number;
  readonly notes_count?: number;
  readonly tasks_count?: number;
}

export interface CRMRecord {
  readonly id: string;
  readonly attributes: CRMAttributes;
  readonly company?: CRMRelated | null;
  readonly contact?: CRMRelated | null;
}

export interface CRMPage {
  readonly items: readonly CRMRecord[];
  readonly page: number;
  readonly per_page: number;
  readonly total: number;
  readonly has_more: boolean;
}

export interface CRMShow {
  readonly data: CRMRecord & {
    readonly people?: readonly CRMRelated[];
    readonly opportunities?: readonly CRMRelated[];
  };
}

export interface CRMSchemaField {
  readonly name: string;
  readonly type: string;
  readonly options?: readonly CRMOption[];
}

export interface CRMSchema {
  readonly custom_fields: Readonly<Record<string, CRMSchemaField>>;
}

export interface CRMListQuery {
  readonly page?: number;
  readonly q?: string;
  readonly include?: readonly string[];
}

/** The singular relations and counts each list carries, so a row needs no second call. */
export const LIST_INCLUDE: Readonly<Record<CRMEntity, readonly string[]>> = {
  people: ['company'],
  companies: ['peopleCount', 'opportunitiesCount'],
  opportunities: ['company', 'contact'],
};

export function fetchCRMList(entity: CRMEntity, query: CRMListQuery = {}): Promise<CRMPage> {
  const params = new URLSearchParams();
  if (query.page !== undefined && query.page > 1) params.set('page', String(query.page));
  if (query.q !== undefined && query.q.trim() !== '') params.set('q', query.q.trim());
  const include = query.include ?? LIST_INCLUDE[entity];
  if (include.length > 0) params.set('include', include.join(','));
  const search = params.toString();
  return getJSON<CRMPage>(`${crmBase}/${entity}${search === '' ? '' : `?${search}`}`);
}

export function fetchCRMRecord(
  entity: CRMEntity,
  id: string,
  include: readonly string[],
): Promise<CRMShow> {
  const search = include.length > 0 ? `?include=${include.join(',')}` : '';
  return getJSON<CRMShow>(`${crmBase}/${entity}/${encodeURIComponent(id)}${search}`);
}

export function fetchCRMSchema(entity: CRMEntity): Promise<CRMSchema> {
  return getJSON<CRMSchema>(`${crmBase}/schema/${entity}`);
}

/** The pipeline reads every deal, a page of 25 at a time (Relaticle's own maximum), up to
 * PIPELINE_MAX_PAGES: past that the board says it shows only part of the pipeline. */
export const PIPELINE_MAX_PAGES = 8;

export async function fetchAllOpportunities(): Promise<{
  readonly items: CRMRecord[];
  readonly truncated: boolean;
}> {
  const items: CRMRecord[] = [];
  for (let page = 1; page <= PIPELINE_MAX_PAGES; page += 1) {
    const result = await fetchCRMList('opportunities', { page });
    items.push(...result.items);
    if (!result.has_more) return { items, truncated: false };
  }
  return { items, truncated: true };
}

function isOption(value: unknown): value is CRMOption {
  return typeof value === 'object' && value !== null && 'label' in value;
}

/** The text a field shows: a choice by its label, a list of choices joined. */
export function fieldText(value: CRMFieldValue | undefined): string {
  if (typeof value === 'string') return value;
  if (typeof value === 'number' || typeof value === 'boolean') return String(value);
  if (Array.isArray(value)) return value.map((item: CRMOption) => item.label).join(', ');
  return isOption(value) ? value.label : '';
}

/** The first of a list field's values (the main email, the main phone). */
export function firstValue(value: CRMFieldValue | undefined): string {
  return Array.isArray(value) ? ((value as readonly CRMOption[])[0]?.label ?? '') : '';
}

export function stageOf(record: CRMRecord): string {
  const stage = record.attributes.custom_fields.stage;
  return isOption(stage) ? stage.id : '';
}

export function amountOf(record: CRMRecord): number {
  const amount = record.attributes.custom_fields.amount;
  return typeof amount === 'number' ? amount : 0;
}

/** A close date as the day it names: Relaticle stores midnight UTC. */
export function closeDateOf(record: CRMRecord): string {
  const date = record.attributes.custom_fields.close_date;
  return typeof date === 'string' ? date.slice(0, 10) : '';
}
