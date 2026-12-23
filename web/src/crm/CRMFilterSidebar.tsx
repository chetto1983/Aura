import type { ReactNode } from 'react';
import { Clock, ListFilter, SlidersHorizontal } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  ACTIVITY_RANGES,
  hasFilters,
  NO_FILTERS,
  pickChoice,
  type ActivityRange,
  type ChoiceField,
  type CRMListFilters,
} from './crmFilters';
import { Button } from '@/components/ui/button';
import { useWideView } from '@/documents/useWideView';
import { useCloseRequest } from '@/shell/useCloseRequest';

interface Props {
  readonly filters: CRMListFilters;
  readonly toggles: readonly (readonly [string, string])[];
  readonly choices: readonly ChoiceField[];
  /** Whether the list offers "Le mie": only companies have an owner. */
  readonly owned: boolean;
  readonly onChange: (filters: CRMListFilters) => void;
  /** On a phone the sidebar has no room beside the list: it covers it while open. */
  readonly open: boolean;
  readonly onClose: () => void;
  /** A record is open beside the list: below `xl` the sidebar steps aside, or the list kept
   * ~400 px and cut its names (UI audit 2026-12-08, M3). */
  readonly yields: boolean;
}

/** Atomic CRM's filter sidebar: a click sets a filter, a second click takes it off. */
export function CRMFilterSidebar({
  filters,
  toggles,
  choices,
  owned,
  onChange,
  open,
  onClose,
  yields,
}: Props) {
  const { t } = useTranslation();
  // On a phone the open sidebar covers the list.
  const covers = !useWideView();
  useCloseRequest(covers && open, onClose);
  const setActivity = (range: ActivityRange) => {
    onChange({ ...filters, activity: filters.activity === range ? null : range });
  };
  const flip = (code: string) => {
    const on = filters.toggles.includes(code);
    onChange({
      ...filters,
      toggles: on ? filters.toggles.filter((item) => item !== code) : [...filters.toggles, code],
    });
  };
  return (
    <aside
      aria-label={t('crm.filters.title')}
      className={`${open ? 'flex' : 'hidden'} w-52 shrink-0 flex-col gap-5 overflow-y-auto border-r border-border px-3 py-3 max-md:absolute max-md:inset-0 max-md:z-10 max-md:w-full max-md:bg-bg ${yields ? 'xl:flex' : 'md:flex'}`}
    >
      <FilterGroup
        icon={<Clock aria-hidden="true" className="size-3.5" />}
        title={t('crm.filters.activity')}
      >
        {ACTIVITY_RANGES.map((range) => (
          <FilterButton
            key={range}
            on={filters.activity === range}
            label={t(`crm.filters.${range}`)}
            onClick={() => {
              setActivity(range);
            }}
          />
        ))}
      </FilterGroup>
      {(owned || toggles.length > 0) && (
        <FilterGroup
          icon={<SlidersHorizontal aria-hidden="true" className="size-3.5" />}
          title={t('crm.filters.flags')}
        >
          {owned && (
            <FilterButton
              on={filters.mine}
              label={t('crm.filters.mine')}
              onClick={() => {
                onChange({ ...filters, mine: !filters.mine });
              }}
            />
          )}
          {toggles.map(([code, label]) => (
            <FilterButton
              key={code}
              on={filters.toggles.includes(code)}
              label={label}
              onClick={() => {
                flip(code);
              }}
            />
          ))}
        </FilterGroup>
      )}
      {choices.map((field) => (
        <FilterGroup
          key={field.code}
          icon={<ListFilter aria-hidden="true" className="size-3.5" />}
          title={field.name}
        >
          {field.options.map((option) => (
            <FilterButton
              key={option.id}
              on={filters.choices[field.code]?.includes(option.id) ?? false}
              label={option.label}
              onClick={() => {
                onChange(pickChoice(filters, field.code, option.id));
              }}
            />
          ))}
        </FilterGroup>
      ))}
      {hasFilters(filters) && (
        <button
          type="button"
          className="self-start text-xs text-text-muted underline-offset-2 hover:text-text hover:underline"
          onClick={() => {
            onChange(NO_FILTERS);
          }}
        >
          {t('crm.filters.clear')}
        </button>
      )}
      <Button type="button" size="sm" className="self-start md:hidden" onClick={onClose}>
        {t('crm.filters.done')}
      </Button>
    </aside>
  );
}

function FilterGroup({
  icon,
  title,
  children,
}: {
  readonly icon: ReactNode;
  readonly title: string;
  readonly children: ReactNode;
}) {
  return (
    <section aria-label={title} className="flex flex-col gap-0.5">
      <h2 className="mb-1 flex items-center gap-1.5 text-xs font-medium uppercase tracking-wide text-text-muted">
        {icon}
        {title}
      </h2>
      {children}
    </section>
  );
}

function FilterButton({
  on,
  label,
  onClick,
}: {
  readonly on: boolean;
  readonly label: string;
  readonly onClick: () => void;
}) {
  return (
    <button
      type="button"
      aria-pressed={on}
      className="aura-crm-filter rounded-md px-2 py-1 text-left text-sm text-text-muted"
      onClick={onClick}
    >
      {label}
    </button>
  );
}
