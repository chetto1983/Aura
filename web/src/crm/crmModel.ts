import type { TFunction } from 'i18next';
import type { IColumnConfig } from '@svar-ui/react-grid';
import type { ColumnConfig, KanbanCard, KanbanInstanceApi } from '@svar-ui/react-kanban';
import {
  amountOf,
  closeDateOf,
  fieldText,
  firstValue,
  stageOf,
  type CRMEntity,
  type CRMOption,
  type CRMRecord,
  type CRMStageTotal,
} from './crmApi';
import { readablePhones } from './phone';
import { HttpError } from '@/api/json';

/** One grid row: the record's id and the texts its columns show. */
export type CRMRow = Readonly<Record<string, string | number | readonly string[]>> & {
  readonly id: string;
};

/** An amount in the currency Relaticle formats its field in, when the cockpit knows it. Grouping
 * is forced: Italian groups no 4-digit number by default, so 9400 stood beside 185.000. */
export function formatAmount(amount: number, language: string, currency?: string): string {
  return amountFormat(language, currency, {
    minimumFractionDigits: 0,
    maximumFractionDigits: 0,
  }).format(amount);
}

function amountFormat(
  language: string,
  currency: string | undefined,
  digits: Intl.NumberFormatOptions,
): Intl.NumberFormat {
  return new Intl.NumberFormat(language, {
    ...digits,
    useGrouping: 'always',
    ...(currency === undefined ? {} : { style: 'currency', currency }),
  });
}

/** A value a record's history shows, as its panel shows it: an amount in its currency, to the
 * cent (the history tells what was written; the pipeline rounds), a date as a day, a phone as
 * read. Anything else, or a value that does not parse, stays as Relaticle wrote it. */
export function historyValue(
  value: string,
  type: string | undefined,
  language: string,
  currency?: string,
): string {
  const amount = Number(value);
  if (type === 'currency' && value.trim() !== '' && Number.isFinite(amount))
    return amountFormat(language, currency, {}).format(amount);
  if (type === 'date' && /^\d{4}-\d{2}-\d{2}/.test(value))
    return formatDay(value.slice(0, 10), language);
  return readablePhones(value);
}

/** The local calendar day of a wall-clock time, as YYYY-MM-DD, to compare with a close date. */
export function localDay(ms: number): string {
  const date = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${String(date.getFullYear())}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

export function formatDay(day: string, language: string): string {
  if (day === '') return '';
  return new Intl.DateTimeFormat(language, {
    day: 'numeric',
    month: 'short',
    year: 'numeric',
  }).format(new Date(`${day}T12:00:00`));
}

const MINUTE_MS = 60_000;

/** "5 minutes ago", "yesterday", "3 months ago": Atomic's last-activity column, in the locale's
 * own words. */
export function relativeTime(iso: string, now: number, language: string): string {
  const format = new Intl.RelativeTimeFormat(language, { numeric: 'auto' });
  const minutes = Math.round((Date.parse(iso) - now) / MINUTE_MS);
  if (minutes === 0) return format.format(0, 'second');
  const steps = [
    [60, 'minute'],
    [24, 'hour'],
    [30, 'day'],
    [12, 'month'],
  ] as const;
  let value = minutes;
  for (const [size, unit] of steps) {
    if (Math.abs(value) < size) return format.format(value, unit);
    value = Math.round(value / size);
  }
  return format.format(value, 'year');
}

/** The two letters an avatar shows: the first of the first two words. */
export function initials(name: string): string {
  const words = name
    .replace(/\[[^\]]*\]/g, ' ')
    .trim()
    .split(/\s+/);
  return words
    .slice(0, 2)
    .map((word) => word.charAt(0).toUpperCase())
    .join('');
}

/** A hue the same name always gets, so a person keeps their colour across lists. */
export function avatarHue(name: string): number {
  let hash = 0;
  for (const char of name) hash = (hash * 31 + (char.codePointAt(0) ?? 0)) % 360;
  return hash;
}

export interface RowContext {
  readonly language: string;
  readonly currency?: string | undefined;
  readonly now: number;
  readonly t: TFunction;
}

/** The second line under a name: a person's role at their company, a company's domain. */
function subtitle(entity: CRMEntity, record: CRMRecord, t: TFunction): string {
  const fields = record.attributes.custom_fields;
  if (entity === 'companies') return firstValue(fields.domains);
  const role = fieldText(fields.job_title);
  const company = record.company?.name ?? '';
  if (role !== '' && company !== '') return t('crm.row.roleAt', { role, company });
  return role || company;
}

/** What a record shows beside its name: the labels of the toggle fields it has on (a company's
 * ICP), then its tags, the options it holds in each of the `tags` fields. */
function badges(
  record: CRMRecord,
  toggles: readonly (readonly [string, string])[],
  tags: readonly string[],
): string[] {
  const fields = record.attributes.custom_fields;
  return [
    ...toggles.filter(([code]) => fields[code] === true).map(([, label]) => label),
    ...tags.flatMap((code) => {
      const held = fields[code];
      return Array.isArray(held) ? (held as readonly CRMOption[]).map((item) => item.label) : [];
    }),
  ];
}

export function crmRow(
  entity: CRMEntity,
  record: CRMRecord,
  context: RowContext,
  toggles: readonly (readonly [string, string])[] = [],
  tags: readonly string[] = [],
): CRMRow {
  const { attributes } = record;
  const { language, now, t } = context;
  const fields = attributes.custom_fields;
  const updated = relativeTime(attributes.updated_at, now, language);
  const named = {
    id: record.id,
    name: attributes.name,
    subtitle: subtitle(entity, record, t),
    badges: badges(record, toggles, tags),
  };
  switch (entity) {
    case 'people':
      return {
        ...named,
        email: firstValue(fields.emails),
        phone: readablePhones(firstValue(fields.phone_number)),
        updated,
      };
    case 'companies':
      return {
        ...named,
        people: attributes.people_count ?? 0,
        deals: attributes.opportunities_count ?? 0,
        updated,
      };
    case 'opportunities':
      return {
        id: record.id,
        name: attributes.name,
        company: record.company?.name ?? '',
        stage: fieldText(fields.stage),
        amount: formatAmount(amountOf(record), language, context.currency),
        close_date: formatDay(closeDateOf(record), language),
        updated,
      };
  }
}

/** SVAR reads a growing column's width as its least (`min-width`, grid-store's cell style): without
 * it the fixed columns take a phone's width and the name shrinks to SVAR's 17 px. */
const NAME_MIN_WIDTH = 200;

/** The fixed columns. Their widths and the name's least fit beside the filters in a 1000 px
 * window, where the deals' name was cut while their stage had room to spare (UI audit 2026-12-08,
 * M4). */
const COLUMN_KEYS: Readonly<Record<CRMEntity, readonly (readonly [string, string, number])[]>> = {
  people: [
    ['email', 'email', 220],
    ['phone', 'phone', 150],
    ['updated', 'updated', 130],
  ],
  companies: [
    ['people', 'people', 100],
    ['deals', 'deals', 100],
    ['updated', 'updated', 130],
  ],
  opportunities: [
    ['company', 'company', 160],
    ['stage', 'stage', 170],
    ['amount', 'amount', 110],
    ['close_date', 'closeDate', 100],
  ],
};

/** The one fixed column a phone keeps beside the name. */
const NARROW_COLUMN: Readonly<Record<CRMEntity, string>> = {
  people: 'phone',
  companies: 'deals',
  opportunities: 'amount',
};

export interface ColumnOptions {
  /** Contacts and companies show their name with an avatar and a second line. */
  readonly nameCell?: IColumnConfig['cell'];
  /** A deal's stage with its colour, as on the pipeline. */
  readonly stageCell?: IColumnConfig['cell'];
  /** A phone: the name and one column, the rest a tap away in the record. */
  readonly narrow?: boolean;
}

export function crmColumns(
  entity: CRMEntity,
  t: TFunction,
  { nameCell, stageCell, narrow = false }: ColumnOptions = {},
): IColumnConfig[] {
  const fixed = COLUMN_KEYS[entity].filter(([id]) => !narrow || id === NARROW_COLUMN[entity]);
  return [
    {
      id: 'name',
      header: t('crm.columns.name'),
      flexgrow: 1,
      width: NAME_MIN_WIDTH,
      resize: true,
      ...(nameCell !== undefined && entity !== 'opportunities' ? { cell: nameCell } : {}),
    },
    ...fixed.map(([id, label, width]) => ({
      id,
      header: t(`crm.columns.${label}`),
      width,
      resize: true,
      ...(id === 'stage' && stageCell !== undefined ? { cell: stageCell } : {}),
    })),
  ];
}

/** A pipeline card: the deal, where it sits, and what its template shows. */
export interface DealCard extends KanbanCard {
  readonly id: string;
  readonly label: string;
  readonly column: string;
  readonly amount: number;
  readonly closeDate: string;
  readonly company: string;
  readonly contact: string;
}

export const NO_STAGE = '__none__';

/** Ten stages side by side: narrow enough that six show on a laptop screen, as on Atomic CRM's. */
const STAGE_WIDTH = 232;

export function dealCard(record: CRMRecord): DealCard {
  return {
    id: record.id,
    label: record.attributes.name,
    column: stageOf(record) || NO_STAGE,
    amount: amountOf(record),
    closeDate: closeDateOf(record),
    company: record.company?.name ?? '',
    contact: record.contact?.name ?? '',
  };
}

/** Relaticle's label for the deals without a stage (OpportunityAggregatesQuery). */
const UNSPECIFIED_STAGE = 'Unspecified';

/** The pipeline's columns are the stage field's options, in the schema's order, each with the
 * count and the sum of its deals in its label: SVAR computes no summary for a column without
 * cards (kanban-store calculateSummaries), and an empty stage must still say 0. A deal without a
 * stage gets a column of its own only when one exists, or while their read failed or is read
 * again (keepNoStage): the column is where the retry is. The label counts what Relaticle counts
 * over the whole CRM when its totals are given, and the loaded cards until then. Relaticle keys
 * a total by the stage's label, so two options with the same label share it. */
export function stageColumns(
  stages: readonly CRMOption[],
  cards: readonly DealCard[],
  summary: (count: number, amount: number) => string,
  noStage: string,
  totals?: readonly CRMStageTotal[],
  keepNoStage = false,
): ColumnConfig[] {
  const columns = stages.map((stage) => ({ id: stage.id, label: stage.label }));
  if (keepNoStage || cards.some((card) => card.column === NO_STAGE))
    columns.push({ id: NO_STAGE, label: noStage });
  const byLabel = new Map(totals?.map((row) => [row.label, row]));
  const NONE = { count: 0, total_amount: 0 };
  return columns.map((column) => {
    const key = column.id === NO_STAGE ? UNSPECIFIED_STAGE : column.label;
    const loaded = cards.filter((card) => card.column === column.id);
    const counted =
      totals === undefined
        ? {
            count: loaded.length,
            total_amount: loaded.reduce((sum, card) => sum + card.amount, 0),
          }
        : (byLabel.get(key) ?? NONE);
    return {
      id: column.id,
      // Two lines, the stage's name over its figures (crm.css, .wx-title): on one line a long
      // stage name wrapped into its own count (UI audit 2026-12-08, M6).
      label: `${column.label}\n${summary(counted.count, counted.total_amount)}`,
      width: STAGE_WIDTH,
      addCard: false,
    };
  });
}

/** The widget's own edits, none of which the pipeline backs: a deal is added, edited and deleted
 * in its panel. A double click on a column would otherwise add a card. */
const REFUSED = ['add-card', 'update-card', 'duplicate-card', 'delete-card'] as const;

/** Lets the pipeline's widget do one thing: drop a deal on another stage, which `move` writes.
 * The widget moves the card at once, and the CRM's answer keeps it there or puts it back. A card
 * cannot be dropped out of every stage, and its order inside a column is not stored. */
export function guardPipeline(
  kanban: Pick<KanbanInstanceApi, 'intercept' | 'getCards'>,
  move: (id: string, stage: string) => void,
): void {
  for (const action of REFUSED) kanban.intercept(action, () => false);
  kanban.intercept('move-card', ({ id, column }) => {
    const from = kanban.getCards().find((card) => card.id === id)?.column as unknown;
    if (column === undefined || column === from || column === NO_STAGE) return false;
    move(String(id), String(column));
    return true;
  });
}

/** The sentence for a failed read, from the route's error code (crm_api_errors.go). */
export function crmErrorText(error: unknown, t: TFunction): string {
  if (!(error instanceof HttpError)) return t('crm.errors.generic');
  return t(`crm.errors.${error.reason}`, {
    message: error.detail,
    defaultValue: t('crm.errors.generic'),
  });
}
