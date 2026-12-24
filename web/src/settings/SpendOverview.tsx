import { useTranslation } from 'react-i18next';
import { hasCapability, IDENTITY_CREATE, type SpendOverviewResponse } from '../admin/adminApi';
import { useAdminIdentities, useSpendOverview } from '../admin/useAdmin';
import { Spinner } from '../components/Spinner';
import { SettingsCard, TextRow } from './SettingsRows';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Item, ItemContent, ItemDescription, ItemTitle } from '@/components/ui/item';

// What OpenRouter says was spent (RBAC-11/CRED-06): the total of its twelve days and who has spent
// most of all time, and apart from them the four figures a technician reads.
//
// This is reconciliation tier (D-08): the figures come from OpenRouter's own key roster and
// analytics, refreshed periodically, and are NEVER the number CRED-05's pre-flight refusal or the
// Credit panel use, which stay on Aura's in-band ledger. The two legitimately disagree during the
// provider's measured 30-40s lag (M-07).
//
// No charting library, as in web/src/chat/displays/ChartDisplay.tsx: a sparkline is an inline SVG
// <polyline> in --color-info.

/** The five KPI metrics, in the order the UI-SPEC's KPI row specifies. */
const KPI_METRIC_ORDER = [
  'total_usage',
  'request_count',
  'tokens_total',
  'cache_hit_rate',
  'blended_cost_per_million_tokens',
] as const;

const KPI_LABEL_KEY: Record<string, string> = {
  total_usage: 'settings.spending.total',
  request_count: 'admin.overview.kpi.requests',
  tokens_total: 'admin.overview.kpi.tokenVolume',
  cache_hit_rate: 'admin.overview.kpi.cacheHitRate',
  blended_cost_per_million_tokens: 'admin.overview.kpi.blendedCost',
};

/** Which metrics render as USD (font-mono, $-prefixed, auto-compact above $1,000). */
const DOLLAR_METRICS = new Set(['total_usage', 'blended_cost_per_million_tokens']);
/** Which metrics render as a compact plain count (requests, tokens). */
const COUNT_METRICS = new Set(['request_count', 'tokens_total']);
/** cache_hit_rate is the only percent-shaped metric in this row. */
const PERCENT_METRICS = new Set(['cache_hit_rate']);

/**
 * The delta-colouring rule is the one place this surface deliberately departs from
 * OpenRouter's own screenshot, which colours every "up" delta green. A rising spend figure
 * is not an achievement, so volume metrics (spend/requests/tokens) render their delta in
 * text-text-muted regardless of sign. Only the two RATE metrics carry direction-aware
 * colour, and in OPPOSITE directions from each other: cache hit rate rising is good
 * (text-success), cost-per-token rising is the one worth flagging (text-warning) — danger
 * stays reserved for the exhausted-credit/critical-cap meaning elsewhere in this app.
 */
function deltaClassName(metric: string, delta: number): string {
  if (delta === 0) return 'text-text-muted';
  const up = delta > 0;
  if (metric === 'cache_hit_rate') return up ? 'text-success' : 'text-warning';
  if (metric === 'blended_cost_per_million_tokens') return up ? 'text-warning' : 'text-success';
  return 'text-text-muted';
}

/** formatKPIValue is auto-compact: a large figure never overruns the tile ($5.52, 3K,
 * 52.1M, 51.5%, $0.11), and a small dollar figure keeps its full two decimals rather than
 * being rounded away by compact notation (which would turn $0.11 into $0.1). */
function formatKPIValue(metric: string, value: number): string {
  if (DOLLAR_METRICS.has(metric)) return formatCompactUsd(value);
  if (COUNT_METRICS.has(metric)) {
    return new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 }).format(
      value,
    );
  }
  if (PERCENT_METRICS.has(metric)) return `${(value * 100).toFixed(1)}%`;
  return String(value);
}

function formatCompactUsd(value: number): string {
  const abs = Math.abs(value);
  if (abs >= 1000) {
    return new Intl.NumberFormat('en', {
      notation: 'compact',
      style: 'currency',
      currency: 'USD',
      maximumFractionDigits: 1,
    }).format(value);
  }
  if (abs === 0 || abs >= 0.01) return `$${value.toFixed(2)}`;
  // Sub-cent: grow precision until the leading significant digit is visible, the same
  // discipline CreditPanel.tsx's formatUsd already established for a ledger-space figure.
  const digits = Math.min(12, 2 - Math.floor(Math.log10(abs)));
  return `$${value.toFixed(digits)}`;
}

function formatDelta(delta: number): string {
  const arrow = delta >= 0 ? '↑' : '↓';
  return `${arrow}${Math.abs(delta).toFixed(1)}%`;
}

/** A 12-point inline SVG sparkline — no charting library, matching ChartDisplay.tsx's own
 * zero-dependency CSS/SVG-only convention. Single series (current period), no legend box
 * (the tile's own label already names what is plotted). */
function Sparkline({ series }: { readonly series: readonly number[] }) {
  if (series.length < 2) return null;
  const width = 100;
  const height = 24;
  const max = Math.max(...series);
  const min = Math.min(...series);
  const range = max - min || 1;
  const points = series
    .map((v, i) => {
      const x = (i / (series.length - 1)) * width;
      const y = height - ((v - min) / range) * height;
      return `${x.toFixed(2)},${y.toFixed(2)}`;
    })
    .join(' ');
  return (
    <svg
      viewBox={`0 0 ${String(width)} ${String(height)}`}
      className="h-6 w-full"
      aria-hidden="true"
    >
      <polyline
        points={points}
        fill="none"
        strokeWidth="1.5"
        style={{ stroke: 'var(--color-info)' }}
      />
    </svg>
  );
}

type KPI = SpendOverviewResponse['kpis'][number];

/** A figure with how it moved against the period before, and its line. */
function FigureRow({ kpi }: { readonly kpi: KPI }) {
  const { t } = useTranslation();
  return (
    <Item>
      <ItemContent className="gap-1">
        <ItemTitle>{t(KPI_LABEL_KEY[kpi.metric] ?? kpi.metric)}</ItemTitle>
        {kpi.delta_percent !== null ? (
          <span className={`text-[0.9rem] ${deltaClassName(kpi.metric, kpi.delta_percent)}`}>
            {formatDelta(kpi.delta_percent)} {t('admin.overview.vsPrevPeriod')}
          </span>
        ) : null}
        <Sparkline series={kpi.series} />
      </ItemContent>
      <span data-slot="item-value" className="shrink-0 font-mono text-text">
        {formatKPIValue(kpi.metric, kpi.value)}
      </span>
    </Item>
  );
}

/** An account with no billed request has no figure to show, and says so instead of zeros. */
function hasSpend(data: SpendOverviewResponse): boolean {
  return (data.kpis.find((kpi) => kpi.metric === 'request_count')?.value ?? 0) !== 0;
}

export function SpendOverview() {
  const { t } = useTranslation();
  const { data, isError } = useSpendOverview();
  // The role of who spent is read off the roster, which React Query reads once for both.
  const identitiesQuery = useAdminIdentities();
  const rosterByID = new Map((identitiesQuery.data ?? []).map((idn) => [idn.id, idn]));

  if (isError) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{t('admin.overview.loadError')}</AlertDescription>
      </Alert>
    );
  }

  if (data === undefined || !hasSpend(data)) {
    return (
      <SettingsCard title={t('settings.spending.lastDays')}>
        <TextRow>
          {data === undefined ? (
            <span role="status" className="flex items-center gap-3 text-text-muted">
              <Spinner />
              {t('admin.overview.loading')}
            </span>
          ) : (
            t('admin.overview.empty')
          )}
        </TextRow>
      </SettingsCard>
    );
  }

  return (
    <>
      {data.over_allocation.triggered ? (
        <p className="rounded-lg border border-warning/40 bg-warning/10 px-4 py-3 text-[0.9rem] text-warning">
          {t('admin.overview.overAllocation')}
          {data.over_allocation.uncapped_keys > 0
            ? ` ${t('admin.overview.uncappedKeys', { keys: data.over_allocation.uncapped_keys })}`
            : null}
        </p>
      ) : null}

      <SettingsCard title={t('settings.spending.lastDays')}>
        {data.kpis
          .filter((kpi) => kpi.metric === 'total_usage')
          .map((kpi) => (
            <FigureRow key={kpi.metric} kpi={kpi} />
          ))}
      </SettingsCard>

      <SettingsCard title={t('settings.spending.topSpenders')}>
        <div role="list" className="divide-y divide-border">
          {data.top_identities.map((row) => {
            const roster = rosterByID.get(row.identity_id);
            const admin =
              roster !== undefined && hasCapability(roster.capabilities, IDENTITY_CREATE);
            return (
              <Item role="listitem" key={row.identity_id}>
                <ItemContent>
                  <ItemTitle className="wrap-anywhere">{row.name}</ItemTitle>
                  <ItemDescription className="wrap-anywhere">
                    {t(admin ? 'admin.roster.adminBadge' : 'admin.roster.memberBadge')} ·{' '}
                    {row.masked_label}
                  </ItemDescription>
                </ItemContent>
                <span data-slot="item-value" className="shrink-0 font-mono text-text">
                  {formatKPIValue('total_usage', row.lifetime_spend)}
                </span>
              </Item>
            );
          })}
        </div>
      </SettingsCard>
    </>
  );
}

/** The other four figures, for the technical card. Nothing until the read has answered. */
export function SpendFigures() {
  const { data } = useSpendOverview();
  if (data === undefined || !hasSpend(data)) return null;
  return KPI_METRIC_ORDER.filter((metric) => metric !== 'total_usage')
    .map((metric) => data.kpis.find((kpi) => kpi.metric === metric))
    .filter((kpi) => kpi !== undefined)
    .map((kpi) => <FigureRow key={kpi.metric} kpi={kpi} />);
}
