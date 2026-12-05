import type { ReactNode } from 'react';
import { Clock, SlidersHorizontal } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  ACTIVITY_RANGES,
  hasFilters,
  NO_FILTERS,
  type ActivityRange,
  type CRMListFilters,
} from './crmFilters';

interface Props {
  readonly filters: CRMListFilters;
  readonly toggles: readonly (readonly [string, string])[];
  readonly onChange: (filters: CRMListFilters) => void;
}

/** Atomic CRM's filter sidebar: a click sets a filter, a second click takes it off. */
export function CRMFilterSidebar({ filters, toggles, onChange }: Props) {
  const { t } = useTranslation();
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
      className="hidden w-52 shrink-0 flex-col gap-5 overflow-y-auto border-r border-border px-3 py-3 md:flex"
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
      {toggles.length > 0 && (
        <FilterGroup
          icon={<SlidersHorizontal aria-hidden="true" className="size-3.5" />}
          title={t('crm.filters.flags')}
        >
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
    <section className="flex flex-col gap-0.5">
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
