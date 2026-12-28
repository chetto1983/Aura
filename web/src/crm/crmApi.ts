import { getJSON, HttpError, httpErrorFrom, sendJSON } from '@/api/json';

/**
 * The team CRM as the cockpit reads it (internal/agui/crm_api.go): Relaticle's own records,
 * unchanged, through one fixed tool per entity and verb. Nothing here names a tool.
 */
export const crmBase = '/api/crm';

export type CRMEntity = 'people' | 'companies' | 'opportunities';

/** A record kind the cockpit reads and writes: the three lists, and the notes and tasks a record
 * shows beside its fields. */
export type CRMKind = CRMEntity | 'notes' | 'tasks';

export interface CRMOption {
  readonly id: string;
  readonly label: string;
  /** What the option means, when the CRM's settings give it one. */
  readonly description?: string;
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
  /** A note's or a task's name: they carry a title, not a name. */
  readonly title?: string;
  readonly company_id?: string | null;
  readonly account_owner_id?: string | null;
  readonly contact_id?: string | null;
  readonly created_at: string;
  readonly updated_at: string;
  readonly custom_fields: Readonly<Record<string, CRMFieldValue>>;
  readonly people_count?: number;
  readonly opportunities_count?: number;
}

export interface CRMRecord {
  readonly id: string;
  readonly attributes: CRMAttributes;
  readonly company?: CRMRelated | null;
  readonly contact?: CRMRelated | null;
  readonly creator?: CRMMember | null;
  /** A task's assignees: a show carries them, a list cannot (Relaticle expands no to-many
   * relation on a list). */
  readonly assignees?: readonly CRMMember[];
  /** A company's owner, when it is asked for. */
  readonly accountOwner?: CRMMember | null;
}

export interface CRMPage {
  readonly items: readonly CRMRecord[];
  readonly page: number;
  readonly per_page: number;
  readonly total: number;
  readonly has_more: boolean;
}

/** A workspace member as Relaticle names one: the creator of a record, a company's owner. */
export interface CRMMember {
  readonly id: string;
  readonly name: string;
}

export interface CRMShow {
  readonly data: CRMRecord & {
    readonly people?: readonly CRMRelated[];
    readonly companies?: readonly CRMRelated[];
    readonly opportunities?: readonly CRMRelated[];
  };
}

export interface CRMSchemaField {
  readonly name: string;
  readonly type: string;
  readonly required?: boolean;
  readonly options?: readonly CRMOption[];
}

export interface CRMSchema {
  readonly custom_fields: Readonly<Record<string, CRMSchemaField>>;
}

/** A condition in Relaticle's filter grammar, such as `{updated_at: {$gte: "..."}}`. */
export type CRMFilter = Readonly<Record<string, unknown>>;

export interface CRMListQuery {
  readonly page?: number;
  readonly q?: string;
  /** `field` or `-field`, the route turns it into Relaticle's sort object. */
  readonly sort?: string;
  readonly filter?: CRMFilter | null;
  readonly include?: readonly string[];
}

/** The singular relations and counts each list carries, so a row needs no second call. */
export const LIST_INCLUDE: Readonly<Record<CRMKind, readonly string[]>> = {
  people: ['company'],
  companies: ['peopleCount', 'opportunitiesCount'],
  opportunities: ['company', 'contact'],
  // A team's note says who wrote it.
  notes: ['creator'],
  tasks: [],
};

export function fetchCRMList(
  entity: CRMKind,
  query: CRMListQuery = {},
  signal?: AbortSignal,
): Promise<CRMPage> {
  const params = new URLSearchParams();
  if (query.page !== undefined && query.page > 1) params.set('page', String(query.page));
  if (query.q !== undefined && query.q.trim() !== '') params.set('q', query.q.trim());
  if (query.sort !== undefined && query.sort !== '') params.set('sort', query.sort);
  if (query.filter != null) params.set('filter', JSON.stringify(query.filter));
  const include = query.include ?? LIST_INCLUDE[entity];
  if (include.length > 0) params.set('include', include.join(','));
  const search = params.toString();
  return getJSON<CRMPage>(`${crmBase}/${entity}${search === '' ? '' : `?${search}`}`, signal);
}

export function fetchCRMRecord(
  entity: CRMKind,
  id: string,
  include: readonly string[],
): Promise<CRMShow> {
  const search = include.length > 0 ? `?include=${include.join(',')}` : '';
  return getJSON<CRMShow>(`${crmBase}/${entity}/${encodeURIComponent(id)}${search}`);
}

/** The person's own CRM account, with the time zone Relaticle counts their days in, and the
 * workspace's members a task may be assigned to. */
export interface CRMAccount {
  readonly user: CRMMember & { readonly timezone: string };
  readonly members: readonly CRMMember[];
}

export const accountQuery = {
  queryKey: ['crm', 'account'],
  queryFn: ({ signal }: { readonly signal?: AbortSignal }) =>
    getJSON<CRMAccount>(`${crmBase}/account`, signal),
  staleTime: Infinity,
  retry: false,
} as const;

/** Relaticle's summary tool, as measured on 2026-12-06: the counts, the pipeline by stage name
 * (stages without deals left out), and the team's tasks due in the reader's time zone. */
export interface CRMSummary {
  readonly as_of: { readonly date: string; readonly timezone: string };
  readonly companies: { readonly total: number };
  readonly people: { readonly total: number };
  readonly notes: { readonly total: number };
  readonly opportunities: {
    readonly total: number;
    readonly by_stage: Readonly<
      Record<string, { readonly count: number; readonly total_amount: number }>
    >;
    readonly total_pipeline_value: number;
    readonly truncated: boolean;
  };
  readonly tasks: {
    readonly total: number;
    readonly overdue: number;
    readonly due_this_week: number;
  };
}

export function fetchCRMSummary(signal?: AbortSignal): Promise<CRMSummary> {
  return getJSON<CRMSummary>(`${crmBase}/summary`, signal);
}

export function fetchCRMSchema(entity: CRMKind): Promise<CRMSchema> {
  return getJSON<CRMSchema>(`${crmBase}/schema/${entity}`);
}

/** What a write sends: the name, the relation ids the entity takes, and the custom fields in
 * the shape Relaticle writes them (a list field as a list of strings, a choice by its id). */
export interface CRMWrite {
  readonly name?: string;
  readonly title?: string;
  readonly company_id?: string;
  readonly contact_id?: string;
  readonly custom_fields?: Readonly<Record<string, unknown>>;
  readonly company_ids?: readonly string[];
  readonly people_ids?: readonly string[];
  readonly opportunity_ids?: readonly string[];
  readonly assignee_ids?: readonly string[];
}

export function createCRMRecord(entity: CRMKind, body: CRMWrite): Promise<CRMShow> {
  return sendJSON<CRMShow>('POST', `${crmBase}/${entity}`, body);
}

/** Sends only the fields that changed: a concurrent edit of another field survives. */
export function updateCRMRecord(entity: CRMKind, id: string, body: CRMWrite): Promise<CRMShow> {
  return sendJSON<CRMShow>('PATCH', `${crmBase}/${entity}/${encodeURIComponent(id)}`, body);
}

/** A stage's deals, counted and summed by Relaticle over the whole CRM. */
export interface CRMStageTotal {
  readonly label: string;
  readonly count: number;
  readonly total_amount: number;
}

/** aggregate-opportunities-tool grouped by stage: each stage keyed by its label. */
export function fetchPipelineTotals(): Promise<{ readonly rows: readonly CRMStageTotal[] }> {
  return getJSON(`${crmBase}/pipeline`);
}

/** A deal dropped on another stage: the write names the stage alone, by its option id, so a
 * concurrent edit of any other field survives. */
export function moveDeal(id: string, stage: string): Promise<CRMShow> {
  return updateCRMRecord('opportunities', id, { custom_fields: { stage } });
}

/** How a note or a task names the record it is linked to: the relation its list filters on
 * (get-crm-schema-tool's filterable_fields) and the list of ids its create takes. The cockpit
 * sends the ids on a create only: on an update they would replace the links. */
const LINK: Readonly<Record<CRMEntity, { readonly filter: string; readonly ids: keyof CRMWrite }>> =
  {
    companies: { filter: 'companies', ids: 'company_ids' },
    people: { filter: 'people', ids: 'people_ids' },
    opportunities: { filter: 'opportunities', ids: 'opportunity_ids' },
  };

/** The person's own delete, confirmed in the cockpit: Relaticle keeps the row, soft deleted, and
 * neither the cockpit nor the agent can bring it back. */
export function deleteCRMRecord(entity: CRMKind, id: string): Promise<unknown> {
  return sendJSON('DELETE', `${crmBase}/${entity}/${encodeURIComponent(id)}`);
}

/** One save in a record's history, as Relaticle's activity tool reads it back. */
export interface CRMHistoryEntry {
  readonly at: string;
  readonly by: string;
  readonly event: string;
  readonly changes: readonly {
    readonly field: string;
    readonly old: string | null;
    readonly new: string | null;
  }[];
  /** Aura's agent run behind the save; null for a person's own change. */
  readonly aura: { readonly run: string; readonly actor: string } | null;
}

export interface CRMHistoryPage {
  readonly items: readonly CRMHistoryEntry[];
  readonly next_page: number | null;
}

/** A record's history over the last 30 days (Relaticle's limit), newest save first, 25 a page. */
export function fetchCRMHistory(
  entity: CRMEntity,
  id: string,
  page: number,
): Promise<CRMHistoryPage> {
  return getJSON<CRMHistoryPage>(
    `${crmBase}/history/${entity}/${encodeURIComponent(id)}?page=${String(page)}`,
  );
}

/** A record's notes or tasks, the newest first: one page of 25. */
export function fetchLinked(
  kind: 'notes' | 'tasks',
  entity: CRMEntity,
  id: string,
): Promise<CRMPage> {
  return fetchCRMList(kind, {
    filter: { [LINK[entity].filter]: { $in: [id] } },
    sort: '-created_at',
  });
}

export function linkTo(entity: CRMEntity, id: string): CRMWrite {
  return { [LINK[entity].ids]: [id] };
}

/** How far a read of a whole list has come: the records read, of the list's total. */
export interface ReadProgress {
  readonly done: number;
  readonly total: number;
}

/** Reads every record of a list, a page of 25 at a time (Relaticle's own maximum), however many
 * pages it takes: a 429 waits in the daemon (internal/mcp/busy_retry.go), so a long read is paced,
 * not cut. It stops between pages, and inside one, when signal aborts. */
export async function fetchAllRecords(
  entity: CRMKind,
  query: Omit<CRMListQuery, 'page'> = {},
  opts: { readonly signal?: AbortSignal; readonly onPage?: (progress: ReadProgress) => void } = {},
): Promise<CRMRecord[]> {
  const items: CRMRecord[] = [];
  for (let page = 1; ; page += 1) {
    opts.signal?.throwIfAborted();
    const result = await fetchCRMList(entity, { ...query, page }, opts.signal);
    items.push(...result.items);
    opts.onPage?.({ done: items.length, total: result.total });
    if (!result.has_more) return items;
  }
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

/** A list field's values (the emails, the phones), each by its label. */
export function fieldLabels(value: CRMFieldValue | undefined): string[] {
  return Array.isArray(value) ? (value as readonly CRMOption[]).map((item) => item.label) : [];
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

/** A file the CRM holds pending until a rich text links it (upload-file's answer). Its url is the
 * daemon's, signed for 30 minutes. */
export interface CRMUploadedFile {
  readonly file_id: string;
  readonly name: string;
  readonly url: string;
  readonly mime_type: string;
  readonly size: number;
}

/** Sends a file to the CRM through the daemon (internal/agui/crm_media_api.go). */
export async function uploadCRMFile(file: File): Promise<CRMUploadedFile> {
  const form = new FormData();
  form.append('file', file, file.name);
  const res = await fetch(`${crmBase}/files`, {
    method: 'POST',
    credentials: 'same-origin',
    body: form,
  });
  if (!res.ok) {
    const error = await httpErrorFrom(res);
    // A 413 with no code is the proxy's: here it refused the file, not a text.
    if (error.status === 413 && error.reason === '') {
      throw new HttpError(413, 'crm_file_too_large');
    }
    throw error;
  }
  return (await res.json()) as CRMUploadedFile;
}
