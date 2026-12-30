import i18n from '@/i18n/i18n';
import { getJSON, HttpError, httpErrorFrom, sendJSON } from '@/api/json';

/**
 * The Documenti view's client (internal/agui/documents_api.go): the library with the fields the
 * operator keeps on each document, and the lists those fields take their values from. Filters
 * carry label ids; the view resolves them to names through the lists.
 */
export const documentsBase = '/api/documents';

/** The three fields a filter picks values for. Its values sit on a document as "type",
 * "counterparty" and "tag". */
export type FilterField = 'type' | 'counterparty' | 'tags';

export const FILTER_FIELDS: readonly FilterField[] = ['type', 'counterparty', 'tags'];

/** One value on a document, with who set it (docfields.Value). */
export interface FieldValue {
  readonly field: string;
  readonly value_key: string;
  readonly value?: unknown;
  readonly set_by: string;
  readonly accepted: boolean;
  readonly evidence?: string;
  readonly set_at: string;
}

/** Why a file cannot be read (docfields.DocumentRow.Unreadable); its words are
 * documents.workspace.unreadable's. */
export type UnreadableReason = 'password' | 'empty' | 'broken' | 'no_text' | 'too_long';

export interface DocumentRow {
  readonly id: string;
  readonly source_key: string;
  readonly file_name: string;
  readonly file_type?: FileType | 'other';
  readonly size_bytes: number;
  readonly indexed_at: string;
  readonly raw_sha256?: string;
  readonly record_id?: string;
  readonly values: readonly FieldValue[];
  /** What the server is not sure enough of to put in a field, at most three a field, best first
   * (docfields.Value). Never also in values. */
  readonly guesses?: readonly FieldValue[];
  readonly reviewed_at?: string;
  readonly needs_review: boolean;
  /** What became of Aura's reading (docfields.DocumentRow.Fill): absent while it is not read yet. */
  readonly fill?: 'filled' | 'skipped' | 'before';
  readonly unreadable?: UnreadableReason;
  /** In a content search, the document's best-scoring passage (docfields.PassageMatch). */
  readonly match?: PassageMatch;
}

export interface PassageMatch {
  readonly text: string;
  readonly locator: string;
}

/** A count per value of each field in the current result, plus how many documents leave each
 * field unassigned. */
export type Facets = Readonly<Record<string, Readonly<Record<string, number>>>>;

export interface DocumentsPage {
  readonly rows: readonly DocumentRow[];
  readonly total: number;
  readonly facets: Facets;
}

/** How much of a result a list request counts: facets brings the total and the facets, total the
 * total alone, only the total and no rows, none the rows alone. */
export type CountMode = 'facets' | 'total' | 'only' | 'none';

/** What a list request brings: total and facets are absent when the request did not ask. */
export interface DocumentsAnswer {
  readonly rows: readonly DocumentRow[];
  readonly total?: number;
  readonly facets?: Facets;
}

export type LabelKind = 'type' | 'counterparty' | 'tag';

export interface Label {
  readonly id: string;
  readonly kind: LabelKind;
  readonly name: string;
  readonly match_algorithm: string;
  readonly match_pattern: string;
  readonly case_insensitive: boolean;
}

export interface CustomField {
  readonly id: string;
  readonly name: string;
  readonly data_type: 'date' | 'monetary' | 'integer' | 'text' | 'select';
  readonly options?: readonly string[];
}

type PerField = Readonly<Record<FilterField, readonly string[]>>;

export const FILE_TYPES = [
  'documents',
  'pdf',
  'word',
  'spreadsheet',
  'presentation',
  'text',
  'image',
  'video',
  'audio',
  'code',
  'all',
] as const;
export type FileType = (typeof FILE_TYPES)[number];
export interface CustomFilter {
  readonly field: string;
  readonly operator: 'eq' | 'unassigned';
  readonly value?: string;
}

/** The filter bar's state. include and exclude hold label ids per field; unassigned names the
 * fields that must be empty. */
export interface DocumentsFilter {
  readonly fileType: FileType;
  readonly inbox: boolean;
  readonly custom: readonly CustomFilter[];
  readonly include: PerField;
  readonly exclude: PerField;
  readonly unassigned: readonly FilterField[];
  readonly tagsMode: 'any' | 'all';
  readonly dateFrom: string;
  readonly dateTo: string;
  /** Words of a document's name, or a phrase of its text. */
  readonly search: string;
}

const NO_VALUES: PerField = { type: [], counterparty: [], tags: [] };

export const EMPTY_FILTER: DocumentsFilter = {
  fileType: 'documents',
  inbox: false,
  custom: [],
  include: NO_VALUES,
  exclude: NO_VALUES,
  unassigned: [],
  tagsMode: 'any',
  dateFrom: '',
  dateTo: '',
  search: '',
};

export interface DocumentsPageRequest {
  readonly sort: string;
  readonly offset: number;
  readonly limit: number;
}

/** documentsQuery spells a filter and a page the way GET /api/documents reads them. */
export function documentsQuery(filter: DocumentsFilter, page: DocumentsPageRequest): string {
  const params = new URLSearchParams();
  for (const field of FILTER_FIELDS) {
    for (const id of filter.include[field]) params.append(field, id);
    for (const id of filter.exclude[field]) params.append(`${field}_not`, id);
  }
  for (const field of filter.unassigned) params.append('unassigned', field);
  if (filter.tagsMode === 'all') params.set('tags_mode', 'all');
  if (filter.dateFrom !== '') params.set('date_from', filter.dateFrom);
  if (filter.dateTo !== '') params.set('date_to', filter.dateTo);
  if (filter.search.trim() !== '') params.set('q', filter.search.trim());
  params.set('file_type', filter.fileType);
  if (filter.inbox) params.set('inbox', 'true');
  if (filter.custom.length) params.set('custom', JSON.stringify(filter.custom));
  if (page.sort !== '') params.set('sort', page.sort);
  params.set('offset', String(page.offset));
  params.set('limit', String(page.limit));
  return params.toString();
}

/** withField adds id to one side of a field, taking it out of the other, or takes it out when it
 * is already there: a value is included, excluded or neither. */
export function withField(
  filter: DocumentsFilter,
  side: 'include' | 'exclude',
  field: FilterField,
  id: string,
): DocumentsFilter {
  const other = side === 'include' ? 'exclude' : 'include';
  const present = filter[side][field].includes(id);
  return {
    ...filter,
    [side]: {
      ...filter[side],
      [field]: present ? filter[side][field].filter((v) => v !== id) : [...filter[side][field], id],
    },
    [other]: { ...filter[other], [field]: filter[other][field].filter((v) => v !== id) },
  };
}

/** A value named without its provenance: what a diff sets or removes (docfields.ValueRef). */
export interface DiffValue {
  readonly field: string;
  readonly value_key: string;
}

/** The change one write makes to documents (docfields.Diff): every value is the operator's. */
export interface FieldsDiff {
  readonly set: readonly DiffValue[];
  readonly remove: readonly DiffValue[];
}

export function isEmptyDiff(diff: FieldsDiff): boolean {
  return diff.set.length === 0 && diff.remove.length === 0;
}

/** One entry of a document's history (docfields.Event). */
export interface HistoryEvent {
  readonly field: string;
  readonly value_key: string;
  readonly action: 'set' | 'accepted' | 'rejected' | 'removed' | 'reviewed' | 'moved' | 'renamed';
  readonly actor: string;
  readonly before?: FieldValue;
  readonly after?: FieldValue;
  readonly at: string;
}

/** A document named for a link (docfields.DocumentRef). */
export interface DocumentRef {
  readonly id: string;
  readonly file_name: string;
}

/** Another document with the same bytes; older when it was indexed no later than this one
 * (docfields.Duplicate). */
export interface Duplicate extends DocumentRef {
  readonly older: boolean;
}

/** One document as its detail reads it: its values, the suggestions the operator rejected, its
 * history, and the other documents with the same bytes. */
export interface DocumentDetail extends DocumentRow {
  readonly rejections: readonly DiffValue[];
  readonly history: readonly HistoryEvent[];
  readonly duplicates: readonly Duplicate[];
}

export type ValueSource = 'rule' | 'copied' | 'aura';

/** sourceOf names who set a value the operator did not, as the history says it: a reading of the text,
 * the decision model and the chat model are all Aura. */
export function sourceOf(setBy: string): ValueSource | null {
  if (setBy === 'operator') return null;
  if (setBy.startsWith('rule:')) return 'rule';
  if (setBy === 'copied') return setBy;
  return ['extractor', 'classifier', 'llm'].includes(setBy) ? 'aura' : null;
}

export function fetchDocuments(
  filter: DocumentsFilter,
  page: DocumentsPageRequest,
  counts: CountMode,
  signal?: AbortSignal,
): Promise<DocumentsAnswer> {
  return getJSON<DocumentsAnswer>(
    `${documentsBase}?${documentsQuery(filter, page)}&counts=${counts}`,
    signal,
  );
}

/** fetchCounted reads a page with its total and facets, and fails when the library leaves either
 * out. */
export async function fetchCounted(
  filter: DocumentsFilter,
  page: DocumentsPageRequest,
  signal?: AbortSignal,
): Promise<DocumentsPage> {
  const { rows, total, facets } = await fetchDocuments(filter, page, 'facets', signal);
  if (total === undefined || facets === undefined)
    throw new Error('the library answered without its counts');
  return { rows, total, facets };
}

/** fetchTotal is how many documents a filter admits, without reading any. */
export async function fetchTotal(filter: DocumentsFilter, signal?: AbortSignal): Promise<number> {
  const answer = await fetchDocuments(filter, { sort: '', offset: 0, limit: 1 }, 'only', signal);
  if (answer.total === undefined) throw new Error('the library answered without its total');
  return answer.total;
}

export async function fetchLabels(
  kind: LabelKind,
  signal?: AbortSignal,
): Promise<readonly Label[]> {
  const out = await getJSON<{ labels: readonly Label[] }>(
    `${documentsBase}/labels?kind=${encodeURIComponent(kind)}`,
    signal,
  );
  return out.labels;
}

export async function fetchCustomFields(signal?: AbortSignal): Promise<readonly CustomField[]> {
  const out = await getJSON<{ fields: readonly CustomField[] }>(
    `${documentsBase}/custom-fields`,
    signal,
  );
  return out.fields;
}

/** filterBody spells a filter the way a bulk selection's body carries it
 * (internal/agui/documents_api.go documentsFilter). */
export function filterBody(filter: DocumentsFilter): Record<string, unknown> {
  return {
    type: filter.include.type,
    counterparty: filter.include.counterparty,
    tags: filter.include.tags,
    type_not: filter.exclude.type,
    counterparty_not: filter.exclude.counterparty,
    tags_not: filter.exclude.tags,
    unassigned: filter.unassigned,
    tags_mode: filter.tagsMode,
    date_from: filter.dateFrom,
    date_to: filter.dateTo,
    q: filter.search.trim(),
    file_type: filter.fileType,
    inbox: filter.inbox,
    custom: filter.custom,
  };
}

/** What a bulk edit applies to: the documents ticked, or every document of a filter minus the
 * ones unticked, with the count the operator confirmed. */
export type BulkSelection =
  | { readonly kind: 'ids'; readonly ids: readonly string[] }
  | {
      readonly kind: 'filter';
      readonly filter: DocumentsFilter;
      readonly exclude: readonly string[];
      readonly expectedCount: number;
    };

/** CountChangedError is a filter that no longer holds the count the operator confirmed:
 * nothing was written, and count is what it holds now. */
export class CountChangedError extends Error {
  readonly count: number;

  constructor(count: number) {
    super(`the filter now holds ${String(count)} documents`);
    this.name = 'CountChangedError';
    this.count = count;
  }
}

/** bulkApply sends one diff to a selection. A 409 is a changed count, thrown as CountChangedError
 * so the view can ask again. */
export async function bulkApply(selection: BulkSelection, diff: FieldsDiff): Promise<number> {
  const body =
    selection.kind === 'ids'
      ? { selection: { ids: selection.ids }, diff }
      : {
          selection: {
            filter: filterBody(selection.filter),
            exclude: selection.exclude,
            expected_count: selection.expectedCount,
          },
          diff,
        };
  const res = await fetch(`${documentsBase}/bulk`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify(body),
  });
  if (res.status === 409) {
    const conflict = (await res.json()) as { count: number };
    throw new CountChangedError(conflict.count);
  }
  if (!res.ok) throw await httpErrorFrom(res);
  const out = (await res.json()) as { applied: number };
  return out.applied;
}

const documentURL = (id: string) => `${documentsBase}/${encodeURIComponent(id)}`;

export function fetchDocument(id: string, signal?: AbortSignal): Promise<DocumentDetail> {
  return getJSON<DocumentDetail>(documentURL(id), signal);
}

/** Where a document stands in a list, from zero, and the ids beside it (docfields.Neighbors):
 * nothing at all when the list no longer holds it. */
export interface DocumentPlace {
  readonly position?: number;
  readonly previous?: string;
  readonly next?: string;
}

export function fetchDocumentPlace(
  id: string,
  filter: DocumentsFilter,
  page: DocumentsPageRequest,
  signal?: AbortSignal,
): Promise<DocumentPlace> {
  return getJSON<DocumentPlace>(
    `${documentURL(id)}/neighbors?${documentsQuery(filter, page)}`,
    signal,
  );
}

/** The documents most like one, best first (docfields.Similar): "dense" normally, "lexical" when
 * the document has no vector and only its words could rank them. */
export interface SimilarDocuments {
  readonly documents: readonly DocumentRef[];
  readonly legs: 'dense' | 'lexical';
}

export function fetchSimilar(id: string, signal?: AbortSignal): Promise<SimilarDocuments> {
  return getJSON<SimilarDocuments>(`${documentURL(id)}/similar`, signal);
}

/** A remark the operator left on a document (docfields.Note): plain text, never markup. */
export interface DocumentNote {
  readonly id: string;
  readonly text: string;
  readonly author: string;
  readonly at: string;
}

const notesURL = (id: string) => `${documentURL(id)}/notes`;

export async function fetchNotes(
  id: string,
  signal?: AbortSignal,
): Promise<readonly DocumentNote[]> {
  return (await getJSON<{ notes: readonly DocumentNote[] }>(notesURL(id), signal)).notes;
}

export async function addNote(id: string, text: string): Promise<DocumentNote> {
  return (await sendJSON<{ note: DocumentNote }>('POST', notesURL(id), { text })).note;
}

export async function deleteNote(id: string, noteId: string): Promise<void> {
  await sendJSON('DELETE', `${notesURL(id)}/${encodeURIComponent(noteId)}`);
}

/** patchDocument writes one document's diff. Removing a value the operator did not set rejects
 * it: the server records the rejection and never suggests the value again. */
export async function patchDocument(
  id: string,
  diff: FieldsDiff,
  signal?: AbortSignal,
): Promise<void> {
  await sendJSON('PATCH', documentURL(id), diff, signal);
}

/** reviewDocument confirms the values the page showed, and answers whether the document is confirmed:
 * one that changed meanwhile keeps it to be checked. */
export async function reviewDocument(
  id: string,
  shown: readonly DiffValue[],
  signal?: AbortSignal,
): Promise<boolean> {
  const url = `${documentURL(id)}/review`;
  return (await sendJSON<{ confirmed: boolean }>('POST', url, { shown }, signal)).confirmed;
}

/** Why a title is refused, as the server's codes say it (internal/agui/documents_title_api.go). */
export const TITLE_REFUSALS = [
  'title_empty',
  'title_too_long',
  'title_characters',
  'title_dot',
  'title_taken',
] as const;
export type TitleRefusal = (typeof TITLE_REFUSALS)[number];

/** titleRefusal is why the server refused a title, or undefined for any other failure. */
export function titleRefusal(err: unknown): TitleRefusal | undefined {
  return err instanceof HttpError ? TITLE_REFUSALS.find((code) => code === err.reason) : undefined;
}

/** saveTitle renames the document's file, which keeps its ending. A document's id is made from its
 * file's name, so it has another one after. */
export function saveTitle(
  id: string,
  title: string,
  signal?: AbortSignal,
): Promise<{ readonly id: string; readonly file_name: string }> {
  return sendJSON('PUT', `${documentURL(id)}/title`, { title }, signal);
}

/** A label as the operator writes it: no id for a new one. */
export type LabelInput = Omit<Label, 'id'>;

/** saveLabel creates a label, or updates the one id names. A label with a rule runs it over the
 * library before the answer, which says how many documents it suggested. */
export function saveLabel(
  label: LabelInput,
  id?: string,
  signal?: AbortSignal,
): Promise<{ readonly label: Label; readonly suggested: number }> {
  return id === undefined
    ? sendJSON('POST', `${documentsBase}/labels`, label, signal)
    : sendJSON('PUT', `${documentsBase}/labels/${encodeURIComponent(id)}`, label, signal);
}

/** deleteLabel removes a label, and takes it off the documents that hold it. */
export async function deleteLabel(id: string): Promise<void> {
  await sendJSON('DELETE', `${documentsBase}/labels/${encodeURIComponent(id)}`);
}

export type CustomFieldInput = Omit<CustomField, 'id'>;

export function saveCustomField(field: CustomFieldInput, id?: string): Promise<CustomField> {
  return id === undefined
    ? sendJSON('POST', `${documentsBase}/custom-fields`, field)
    : sendJSON('PUT', `${documentsBase}/custom-fields/${encodeURIComponent(id)}`, field);
}

export async function deleteCustomField(id: string): Promise<void> {
  await sendJSON('DELETE', `${documentsBase}/custom-fields/${encodeURIComponent(id)}`);
}

/** errorMessage is what a person reads of a failed write, in the page's own words: the server's
 * sentence is English and names internal ids (writeDocumentsError). */
export function errorMessage(err: unknown): string {
  if (!(err instanceof HttpError)) return i18n.t('documents.workspace.said.retry');
  if (err.status === 404) return i18n.t('documents.workspace.said.gone');
  if (err.reason === 'name_taken') return i18n.t('documents.workspace.said.taken');
  return i18n.t(`documents.workspace.said.${err.status === 400 ? 'check' : 'retry'}`);
}
