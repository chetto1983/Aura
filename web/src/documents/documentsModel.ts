import type {
  DocumentRow,
  DocumentsFilter,
  FieldValue,
  FilterField,
  Label,
  LabelKind,
} from './documentsApi';
import { FILTER_FIELDS } from './documentsApi';
import { formatDay } from '@/lib/day';

const PROPOSED_PREFIX = 'new:';

/** proposedName is the name inside a key that names a label on no list yet ("new:<name>"), and
 * undefined for any other key. No page shows the key itself. */
export function proposedName(key: string): string | undefined {
  return key.startsWith(PROPOSED_PREFIX) ? key.slice(PROPOSED_PREFIX.length) : undefined;
}

/** The label kind a filter field takes its values from. */
export const KIND_OF: Readonly<Record<FilterField, LabelKind>> = {
  type: 'type',
  counterparty: 'counterparty',
  tags: 'tag',
};

/** The value field a filter field reads on a document. */
export const VALUE_FIELD: Readonly<Record<FilterField, string>> = {
  type: 'type',
  counterparty: 'counterparty',
  tags: 'tag',
};

/** The filter field, and so the list, behind a value field that holds label ids. */
export const LIST_OF: Readonly<Partial<Record<string, FilterField>>> = {
  type: 'type',
  counterparty: 'counterparty',
  tag: 'tags',
};

export type LabelNames = Readonly<Record<FilterField, ReadonlyMap<string, string>>>;

export function labelNames(lists: Readonly<Record<FilterField, readonly Label[]>>): LabelNames {
  const names = (labels: readonly Label[]) =>
    new Map(labels.map((label) => [label.id, label.name]));
  return {
    type: names(lists.type),
    counterparty: names(lists.counterparty),
    tags: names(lists.tags),
  };
}

/** valuesFor is a document's values on one column: a filter field, the date or a custom field. */
export function valuesFor(row: DocumentRow, column: string): readonly FieldValue[] {
  const field = column in VALUE_FIELD ? VALUE_FIELD[column as FilterField] : column;
  return row.values.filter((value) => value.field === field);
}

/** titleOf is a file's name without its ending, which a picture and a list's row show. A name that
 * is only an ending, or ends in a number ("n.12"), stays whole. */
export function titleOf(fileName: string): string {
  return fileName.replace(/(?<=.)\.(?=[a-z0-9]*[a-z])[a-z0-9]{1,5}$/i, '');
}

/** What a picture was made from: a new one is asked for again after a failure. */
export const revisionOf = (row: DocumentRow) => row.raw_sha256 ?? row.indexed_at;

/** pictureURL is the picture the library keeps of a document's first page. */
export function pictureURL(row: DocumentRow): string {
  return `/api/documents/${encodeURIComponent(row.id)}/thumbnail?v=${encodeURIComponent(revisionOf(row))}`;
}

/** paperWords is what a paper says of itself: who it is from, its type and day, and its tags. unknown
 * stands for a label that is on no list. */
export function paperWords(row: DocumentRow, names: LabelNames, unknown: string, language: string) {
  const named = (field: FilterField) =>
    valuesFor(row, field).map(
      ({ value_key: key }) => proposedName(key) ?? names[field].get(key) ?? unknown,
    );
  const day = valuesFor(row, 'document_date')[0]?.value_key ?? '';
  // A value that is no day is printed as it is: formatting it would throw, and take the list down.
  const shownDay = Number.isNaN(Date.parse(`${day}T12:00:00`)) ? day : formatDay(day, language);
  return {
    correspondent: named('counterparty')[0],
    known: [named('type')[0], shownDay].filter(Boolean).join(' · '),
    tags: named('tags'),
  };
}

/** isNarrowed reports a filter, beside the search's words, that may keep a document off the list. */
export function isNarrowed(filter: DocumentsFilter): boolean {
  return (
    filter.inbox ||
    filter.fileType !== 'documents' ||
    filter.custom.length > 0 ||
    filter.unassigned.length > 0 ||
    filter.dateFrom !== '' ||
    filter.dateTo !== '' ||
    FILTER_FIELDS.some(
      (field) => filter.include[field].length > 0 || filter.exclude[field].length > 0,
    )
  );
}

/** displayDate renders an ISO day in the cockpit language, independent of the time zone. */
export function displayDate(iso: string, language: string): string {
  const day = new Date(`${iso}T00:00:00Z`);
  if (Number.isNaN(day.getTime())) return iso;
  return new Intl.DateTimeFormat(language, {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    timeZone: 'UTC',
  }).format(day);
}

/** One active filter, as a chip the operator removes with a click. */
export interface FilterChip {
  readonly key: string;
  readonly field: FilterField | 'date';
  readonly label: string;
  readonly excluded: boolean;
  readonly remove: (filter: DocumentsFilter) => DocumentsFilter;
}

/** filterChips lists every active filter but the search box and the review switch, which show
 * themselves. */
export function filterChips(
  filter: DocumentsFilter,
  names: LabelNames,
  words: { readonly unassigned: string; readonly unknown: string },
  dateLabel: (from: string, to: string) => string,
): readonly FilterChip[] {
  const chips: FilterChip[] = [];
  for (const field of FILTER_FIELDS) {
    for (const side of ['include', 'exclude'] as const) {
      for (const id of filter[side][field]) {
        chips.push({
          key: `${side}:${field}:${id}`,
          field,
          label: names[field].get(id) ?? words.unknown,
          excluded: side === 'exclude',
          remove: (f) => ({
            ...f,
            [side]: { ...f[side], [field]: f[side][field].filter((v) => v !== id) },
          }),
        });
      }
    }
    if (filter.unassigned.includes(field)) {
      chips.push({
        key: `unassigned:${field}`,
        field,
        label: words.unassigned,
        excluded: false,
        remove: (f) => ({ ...f, unassigned: f.unassigned.filter((v) => v !== field) }),
      });
    }
  }
  if (filter.dateFrom !== '' || filter.dateTo !== '') {
    chips.push({
      key: 'date',
      field: 'date',
      label: dateLabel(filter.dateFrom, filter.dateTo),
      excluded: false,
      remove: (f) => ({ ...f, dateFrom: '', dateTo: '' }),
    });
  }
  return chips;
}
