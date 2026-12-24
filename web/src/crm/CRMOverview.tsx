import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { fetchCRMSummary, type CRMEntity, type CRMSummary } from './crmApi';
import { crmErrorText, formatAmount } from './crmModel';
import { DUE_GROUPS } from './myTasks';
import { optionColorClass } from './optionColors';
import { stagesSource } from './settings/settingsApi';
import { useCRMCurrency } from './useCRMCurrency';
import { useMyTasks } from './useMyTasks';
import { Button } from '@/components/ui/button';
import { formatDay } from '@/lib/day';

interface Props {
  readonly onEntity: (entity: CRMEntity) => void;
  readonly onPipeline: () => void;
  readonly onMine: () => void;
}

interface StageRow {
  readonly name: string;
  readonly color: string | null;
  readonly count: number;
  readonly amount: number;
}

/** The stages in the board's order with their colours, each with the deals Relaticle counted in
 * it; a stage the summary names that the settings do not (renamed between the two reads) last. */
function stageRows(
  summary: CRMSummary,
  stages: readonly { readonly name: string; readonly color: string | null }[],
): StageRow[] {
  const counted = summary.opportunities.by_stage;
  const rows = stages.map((stage) => ({
    name: stage.name,
    color: stage.color,
    count: counted[stage.name]?.count ?? 0,
    amount: counted[stage.name]?.total_amount ?? 0,
  }));
  for (const [name, stage] of Object.entries(counted)) {
    if (!stages.some((known) => known.name === name)) {
      rows.push({ name, color: null, count: stage.count, amount: stage.total_amount });
    }
  }
  return rows;
}

/** "Panoramica": what Relaticle's summary counts (the records, the pipeline by stage, the team's
 * tasks due) and the reader's own tasks due, each leading to the list it counts. Nothing here is
 * computed that Relaticle already computes. */
export function CRMOverview({ onEntity, onPipeline, onMine }: Props) {
  const { t, i18n } = useTranslation();
  const currency = useCRMCurrency('opportunities', 'amount');
  const summary = useQuery({
    queryKey: ['crm', 'summary'],
    queryFn: ({ signal }) => fetchCRMSummary(signal),
    retry: false,
  });
  const stages = useQuery({
    queryKey: stagesSource.key,
    queryFn: stagesSource.fetch,
    retry: false,
  });
  const mine = useMyTasks();
  const failed = summary.error ?? stages.error;
  if (failed !== null) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-2">
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(failed, t)}
        </p>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            if (summary.isError) void summary.refetch();
            if (stages.isError) void stages.refetch();
          }}
        >
          {t('crm.retry')}
        </Button>
      </div>
    );
  }
  if (summary.data === undefined || stages.data === undefined) {
    return (
      <p role="status" className="grid flex-1 place-items-center text-sm text-text-muted">
        {t('crm.loading')}
      </p>
    );
  }
  const data = summary.data;
  const amount = (value: number) => formatAmount(value, i18n.language, currency);
  const rows = stageRows(data, stages.data.options);
  const widest = Math.max(1, ...rows.map((row) => row.amount));
  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto px-4 py-4 [scrollbar-gutter:stable]">
      <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
        <p className="text-xs text-text-muted">
          {t('crm.overview.asOf', { day: formatDay(data.as_of.date, i18n.language) })}
        </p>
        <ul className="grid grid-cols-2 gap-3 md:grid-cols-4">
          <Tile
            label={t('crm.tabs.people')}
            value={String(data.people.total)}
            onOpen={() => {
              onEntity('people');
            }}
          />
          <Tile
            label={t('crm.tabs.companies')}
            value={String(data.companies.total)}
            onOpen={() => {
              onEntity('companies');
            }}
          />
          <Tile
            label={t('crm.tabs.opportunities')}
            value={String(data.opportunities.total)}
            onOpen={onPipeline}
          />
          <Tile
            label={t('crm.overview.value')}
            value={amount(data.opportunities.total_pipeline_value)}
            onOpen={onPipeline}
          />
        </ul>

        <section aria-label={t('crm.overview.stages')} className="flex flex-col gap-2">
          <h2 className="text-sm font-semibold text-text">{t('crm.overview.stages')}</h2>
          <table className="w-full text-sm">
            <thead className="sr-only">
              <tr>
                <th scope="col">{t('crm.overview.stage')}</th>
                <th scope="col">{t('crm.overview.deals')}</th>
                <th scope="col">{t('crm.overview.amount')}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <tr key={row.name} className={optionColorClass(row.color)}>
                  <th scope="row" className="w-56 py-1 pr-3 text-left font-normal text-text">
                    <span className="flex items-center gap-2">
                      <span aria-hidden="true" className="aura-crm-dot" />
                      {row.name}
                    </span>
                  </th>
                  <td className="py-1 pr-3">
                    <span className="flex items-center gap-2">
                      <span className="w-6 text-right text-text-muted tabular-nums">
                        {row.count}
                      </span>
                      <span aria-hidden="true" className="h-2 flex-1 rounded-r-[4px] bg-surface-3">
                        <span
                          className="aura-crm-bar block h-2 rounded-r-[4px]"
                          style={{ width: `${String((row.amount / widest) * 100)}%` }}
                        />
                      </span>
                    </span>
                  </td>
                  <td className="w-28 py-1 text-right text-text tabular-nums">
                    {amount(row.amount)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {data.opportunities.truncated && (
            <p className="text-xs text-text-muted">{t('crm.overview.truncated')}</p>
          )}
        </section>

        <section aria-label={t('crm.overview.tasks')} className="flex flex-col gap-2">
          <h2 className="text-sm font-semibold text-text">{t('crm.overview.tasks')}</h2>
          {mine.error !== null ? (
            <p role="alert" className="text-sm text-danger">
              {crmErrorText(mine.error, t)}
            </p>
          ) : (
            <ul className="grid grid-cols-2 gap-3 md:grid-cols-4">
              {DUE_GROUPS.filter((group) => group !== 'later' && group !== 'none').map((group) => (
                <Tile
                  key={group}
                  label={t(`crm.mine.groups.${group}`)}
                  value={
                    mine.groups === undefined ? '…' : String(mine.groups.get(group)?.length ?? 0)
                  }
                  onOpen={onMine}
                />
              ))}
            </ul>
          )}
          <p className="text-xs text-text-muted">
            {t('crm.overview.team', {
              overdue: data.tasks.overdue,
              week: data.tasks.due_this_week,
            })}
          </p>
        </section>
      </div>
    </div>
  );
}

/** A count that opens the list it counts. */
function Tile({
  label,
  value,
  onOpen,
}: {
  readonly label: string;
  readonly value: string;
  readonly onOpen: () => void;
}) {
  return (
    <li>
      <button
        type="button"
        aria-label={`${label} ${value}`}
        className="flex w-full flex-col gap-1 rounded-md border border-border bg-surface px-3 py-2 text-left hover:bg-surface-3"
        onClick={onOpen}
      >
        <span className="text-xs text-text-muted">{label}</span>
        <span className="text-xl font-semibold text-text tabular-nums">{value}</span>
      </button>
    </li>
  );
}
