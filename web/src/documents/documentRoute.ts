import {
  documentsQuery,
  EMPTY_FILTER,
  FILE_TYPES,
  FILTER_FIELDS,
  type DocumentsFilter,
  type DocumentsPageRequest,
  type CustomFilter,
} from './documentsApi';
import { readDisplay } from './documentsPrefs';
import type { DocumentDisplay, SavedView } from './workspaceApi';

export interface DocumentQuery {
  readonly filter: DocumentsFilter;
  readonly page: DocumentsPageRequest;
  readonly display: DocumentDisplay;
}

/** A page of the list. An address that names another size opens with this one. */
const PAGE_SIZE = 50;

/** The orders a list can have: the newest first, or by the document's date or its title, which the
 * table's headers also turn round. Any other in an address reads as the first. */
const SORTS: readonly string[] = [
  '-indexed_at',
  '-document_date',
  'document_date',
  'file_name',
  '-file_name',
];

export const DOCUMENT_DESTINATIONS = ['library', 'inbox', 'lists', 'files', 'trash'] as const;

function customFilters(raw: string | null): readonly CustomFilter[] {
  try {
    const value: unknown = JSON.parse(raw ?? '[]');
    if (!Array.isArray(value)) return [];
    return value
      .filter((item: unknown): item is CustomFilter => {
        if (!item || typeof item !== 'object') return false;
        const field = item as Record<string, unknown>;
        return (
          typeof field.field === 'string' &&
          field.field.startsWith('custom:') &&
          (field.operator === 'unassigned' ||
            (field.operator === 'eq' && typeof field.value === 'string'))
        );
      })
      .map((item) =>
        item.operator === 'unassigned' ? { field: item.field, operator: item.operator } : item,
      );
  } catch {
    return [];
  }
}

/** The view an address or a saved view names: 'compact' is the list's old name. */
function displayOf(name: string | null): DocumentDisplay | undefined {
  if (name === 'cards') return 'cards';
  return name === 'table' || name === 'compact' ? 'table' : undefined;
}

export function readDocumentQuery(search: string): DocumentQuery {
  const params = new URLSearchParams(search);
  const kind = params.get('file_type');
  const offset = Number(params.get('offset') ?? 0);
  const sort = params.get('sort') ?? '';
  const display = params.get('display');
  const perField = (suffix: string) => ({
    type: params.getAll(`type${suffix}`),
    counterparty: params.getAll(`counterparty${suffix}`),
    tags: params.getAll(`tags${suffix}`),
  });
  return {
    filter: {
      ...EMPTY_FILTER,
      fileType: FILE_TYPES.find((value) => value === kind) ?? 'documents',
      search: params.get('q') ?? '',
      inbox: params.get('inbox') === 'true',
      tagsMode: params.get('tags_mode') === 'all' ? 'all' : 'any',
      dateFrom: params.get('date_from') ?? '',
      dateTo: params.get('date_to') ?? '',
      include: perField(''),
      exclude: perField('_not'),
      unassigned: FILTER_FIELDS.filter((field) => params.getAll('unassigned').includes(field)),
      custom: customFilters(params.get('custom')),
    },
    page: {
      sort: SORTS.includes(sort) ? sort : '-indexed_at',
      offset: Number.isSafeInteger(offset) && offset >= 0 ? offset : 0,
      limit: PAGE_SIZE,
    },
    display: displayOf(display) ?? readDisplay(),
  };
}

export function writeDocumentQuery(query: DocumentQuery): string {
  const params = new URLSearchParams(documentsQuery(query.filter, query.page));
  params.set('display', query.display);
  return params.toString();
}

/** What two addresses of the same list have in common, whatever the page and the view. */
export function listKey(search: string): string {
  const { filter, page } = readDocumentQuery(search);
  return writeDocumentQuery({ filter, page: { ...page, offset: 0 }, display: 'cards' });
}

/** The papers to check, in the order the strip over the list shows them. */
export function toCheckHref(id: string, display: DocumentDisplay): string {
  return documentHref(id, '/documents/inbox', {
    filter: { ...EMPTY_FILTER, inbox: true },
    page: { sort: SORTS[0] ?? '', offset: 0, limit: PAGE_SIZE },
    display,
  });
}

function resultPath(path: string | null): string {
  return path === '/documents/inbox' ? path : '/documents/library';
}

/** The history's note on a paper opened from the list on screen: its way back is that step. */
export const FROM_LIST = { fromList: true } as const;

export function openedFromList(state: unknown): boolean {
  return typeof state === 'object' && state !== null && 'fromList' in state;
}

export function documentHref(id: string, from: string, query: DocumentQuery): string {
  const params = new URLSearchParams(writeDocumentQuery(query));
  params.set('from', resultPath(from));
  return `/documents/document/${encodeURIComponent(id)}?${params.toString()}`;
}

export function resultHref(params: URLSearchParams): string {
  return `${resultPath(params.get('from'))}?${writeDocumentQuery(readDocumentQuery(params.toString()))}`;
}

export function savedViewHref(view: SavedView): string {
  const query = readDocumentQuery(view.query);
  return `/documents/${query.filter.inbox ? 'inbox' : 'library'}?${writeDocumentQuery({ ...query, page: { ...query.page, offset: 0 }, display: displayOf(view.display) ?? query.display })}`;
}
