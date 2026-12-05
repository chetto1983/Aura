import type { TFunction } from 'i18next';
import type { IColumnConfig } from '@svar-ui/react-grid';
import type { ColumnConfig, KanbanCard } from '@svar-ui/react-kanban';
import {
  amountOf,
  closeDateOf,
  fieldText,
  firstValue,
  stageOf,
  type CRMEntity,
  type CRMOption,
  type CRMRecord,
} from './crmApi';
import { HttpError } from '@/api/json';

/** One grid row: the record's id and the texts its columns show. */
export type CRMRow = Readonly<Record<string, string | number>> & { readonly id: string };

/** Relaticle stores an amount without the currency the cockpit could show: the workspace's
 * amount field carries no currency code (its default would be USD), so the number stands alone. */
export function formatAmount(amount: number, language: string): string {
  return new Intl.NumberFormat(language, { maximumFractionDigits: 0 }).format(amount);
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

export function crmRow(entity: CRMEntity, record: CRMRecord, language: string): CRMRow {
  const { attributes } = record;
  const fields = attributes.custom_fields;
  const updated = formatDay(attributes.updated_at.slice(0, 10), language);
  switch (entity) {
    case 'people':
      return {
        id: record.id,
        name: attributes.name,
        company: record.company?.name ?? '',
        job_title: fieldText(fields.job_title),
        email: firstValue(fields.emails),
        phone: firstValue(fields.phone_number),
        updated,
      };
    case 'companies':
      return {
        id: record.id,
        name: attributes.name,
        domain: firstValue(fields.domains),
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
        amount: formatAmount(amountOf(record), language),
        close_date: formatDay(closeDateOf(record), language),
        updated,
      };
  }
}

const COLUMN_KEYS: Readonly<Record<CRMEntity, readonly (readonly [string, string, number])[]>> = {
  people: [
    ['company', 'company', 220],
    ['job_title', 'jobTitle', 200],
    ['email', 'email', 240],
    ['phone', 'phone', 150],
    ['updated', 'updated', 120],
  ],
  companies: [
    ['domain', 'domain', 220],
    ['people', 'people', 100],
    ['deals', 'deals', 110],
    ['updated', 'updated', 120],
  ],
  opportunities: [
    ['company', 'company', 220],
    ['stage', 'stage', 190],
    ['amount', 'amount', 120],
    ['close_date', 'closeDate', 130],
  ],
};

export function crmColumns(entity: CRMEntity, t: TFunction): IColumnConfig[] {
  return [
    { id: 'name', header: t('crm.columns.name'), flexgrow: 1, resize: true },
    ...COLUMN_KEYS[entity].map(([id, label, width]) => ({
      id,
      header: t(`crm.columns.${label}`),
      width,
      resize: true,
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

/** Ten stages side by side: narrow enough that most of the pipeline shows on a laptop screen. */
const STAGE_WIDTH = 264;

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

/** The pipeline's columns are the stage field's options, in the schema's order, each with the
 * count and the sum of its deals in the header. A deal without a stage gets a column of its own
 * only when one exists. */
export function stageColumns(
  stages: readonly CRMOption[],
  cards: readonly DealCard[],
  summary: (count: number, amount: number) => string,
  noStage: string,
): ColumnConfig[] {
  const columns: ColumnConfig[] = stages.map((stage) => ({
    id: stage.id,
    label: stage.label,
    width: STAGE_WIDTH,
  }));
  if (cards.some((card) => card.column === NO_STAGE))
    columns.push({ id: NO_STAGE, label: noStage });
  return columns.map((column) => ({
    ...column,
    summaries: [
      {
        id: 'total',
        calculate: (columnCards) => columnCards as readonly DealCard[],
        format: (columnCards: readonly DealCard[]) =>
          summary(
            columnCards.length,
            columnCards.reduce((sum, card) => sum + card.amount, 0),
          ),
      },
    ],
  }));
}

/** The sentence for a failed read, from the route's error code (crm_api_errors.go). */
export function crmErrorText(error: unknown, t: TFunction): string {
  if (!(error instanceof HttpError)) return t('crm.errors.generic');
  return t(`crm.errors.${error.reason}`, {
    message: error.detail,
    defaultValue: t('crm.errors.generic'),
  });
}
