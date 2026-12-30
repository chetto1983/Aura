import type { ReactNode } from 'react';
import { ChevronDown, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  EMPTY_FILTER,
  type CustomField,
  type DocumentsFilter,
  type Facets,
  type FilterField,
  type Label,
} from './documentsApi';
import { displayDate, filterChips, isNarrowed, type LabelNames } from './documentsModel';
import { FieldMenu } from './FieldMenu';
import { CustomFilterChips } from './CustomFilters';
import { DocumentSearchBox } from './DocumentSearchBox';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';

interface FilterBarProps {
  /** Beside the search. */
  readonly upload: ReactNode;
  /** At the end of the filters' row: the views and the more button. */
  readonly children: ReactNode;
  readonly filter: DocumentsFilter;
  readonly onChange: (filter: DocumentsFilter) => void;
  readonly facets: Facets;
  readonly lists: Readonly<Record<FilterField, readonly Label[]>>;
  readonly names: LabelNames;
  readonly customFields: readonly CustomField[];
}

const FIELD_LABEL: Readonly<Record<FilterField, string>> = {
  type: 'documents.columns.type',
  counterparty: 'documents.columns.counterparty',
  tags: 'documents.columns.tags',
};

/** The menus in the order the toolbar shows them. */
const MENUS: readonly FilterField[] = ['counterparty', 'type', 'tags'];

/**
 * The toolbar above the list: the search and the upload, then one dropdown per list with its counts,
 * the date, the active filters as chips and Azzera filtri. On a phone the filters scroll in one row.
 * It sits outside the grid, so typing in it never reaches the grid's keyboard handling.
 */
export function FilterBar(props: FilterBarProps) {
  const { filter, onChange, facets, lists, names, customFields } = props;
  const { t, i18n } = useTranslation();
  const chips = filterChips(
    filter,
    names,
    { unassigned: t('documents.filters.unassigned'), unknown: t('documents.unknownLabel') },
    (from, to) =>
      [
        from && `${t('documents.filters.from')} ${displayDate(from, i18n.language)}`,
        to && `${t('documents.filters.to')} ${displayDate(to, i18n.language)}`,
      ]
        .filter(Boolean)
        .join(' '),
  );

  return (
    <div className="flex flex-col gap-2 px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <DocumentSearchBox
          value={filter.search}
          onSearch={(search) => {
            onChange({ ...filter, search });
          }}
        />
        {props.upload}
      </div>
      <div className="flex items-start gap-2">
        {/* The padding keeps a focus ring clear of the scroller's edge. */}
        <div className="scroll-rail -m-1 flex min-w-0 flex-1 items-center gap-2 overflow-x-auto p-1 md:flex-wrap md:overflow-visible">
          {MENUS.map((field) => (
            <FieldMenu
              key={field}
              field={field}
              label={t(FIELD_LABEL[field])}
              labels={lists[field]}
              facets={facets}
              filter={filter}
              onChange={onChange}
            />
          ))}
          <DateMenu filter={filter} onChange={onChange} />
          <CustomFilterChips fields={customFields} filter={filter} onChange={onChange} />
          {chips.map((chip) => {
            const field =
              chip.field === 'date' ? t('documents.filters.date') : t(FIELD_LABEL[chip.field]);
            const text = t(chip.excluded ? 'documents.filters.chipNot' : 'documents.filters.chip', {
              field,
              value: chip.label,
            });
            return (
              <Button
                key={chip.key}
                type="button"
                size="sm"
                variant="outline"
                title={t('documents.filters.removeChip', { field, value: chip.label })}
                className="shrink-0 rounded-full border-info/60 bg-info/10 font-semibold"
                onClick={() => {
                  onChange(chip.remove(filter));
                }}
              >
                {text}
                <X aria-hidden="true" data-icon="inline-end" />
              </Button>
            );
          })}
          {/* The inbox is the page, not a filter to clear. */}
          {(isNarrowed({ ...filter, inbox: false }) || filter.search.trim() !== '') && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="shrink-0 text-info"
              onClick={() => {
                onChange({ ...EMPTY_FILTER, inbox: filter.inbox });
              }}
            >
              {t('documents.filters.reset')}
            </Button>
          )}
        </div>
        {props.children}
      </div>
    </div>
  );
}

function isoDay(date: Date): string {
  return date.toISOString().slice(0, 10);
}

function yearRange(year: number): readonly [string, string] {
  return [`${String(year)}-01-01`, `${String(year)}-12-31`];
}

/** The date filter: a range, and the presets an office reaches for. */
function DateMenu({
  filter,
  onChange,
}: {
  readonly filter: DocumentsFilter;
  readonly onChange: (f: DocumentsFilter) => void;
}) {
  const { t } = useTranslation();
  // Each preset reads the clock when it is chosen, not when the menu renders.
  const presets: readonly {
    readonly label: string;
    readonly range: (now: Date) => readonly [string, string];
  }[] = [
    { label: t('documents.filters.thisYear'), range: (now) => yearRange(now.getUTCFullYear()) },
    { label: t('documents.filters.lastYear'), range: (now) => yearRange(now.getUTCFullYear() - 1) },
    {
      label: t('documents.filters.last30'),
      range: (now) => [isoDay(new Date(now.getTime() - 30 * 86_400_000)), isoDay(now)],
    },
  ];
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="shrink-0 rounded-full bg-surface"
          aria-label={t('documents.filters.date')}
        >
          {t('documents.filters.date')}
          <ChevronDown aria-hidden="true" data-icon="inline-end" />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        aria-label={t('documents.filters.date')}
        align="start"
        className="flex w-72 flex-col gap-2 p-3"
      >
        <div className="flex flex-wrap gap-1">
          {presets.map((preset) => (
            <Button
              key={preset.label}
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                const [dateFrom, dateTo] = preset.range(new Date());
                onChange({ ...filter, dateFrom, dateTo });
              }}
            >
              {preset.label}
            </Button>
          ))}
        </div>
        <label className="flex items-center gap-2 text-sm">
          <span className="w-8">{t('documents.filters.from')}</span>
          <Input
            type="date"
            value={filter.dateFrom}
            onChange={(e) => {
              onChange({ ...filter, dateFrom: e.target.value });
            }}
          />
        </label>
        <label className="flex items-center gap-2 text-sm">
          <span className="w-8">{t('documents.filters.to')}</span>
          <Input
            type="date"
            value={filter.dateTo}
            onChange={(e) => {
              onChange({ ...filter, dateTo: e.target.value });
            }}
          />
        </label>
      </PopoverContent>
    </Popover>
  );
}
