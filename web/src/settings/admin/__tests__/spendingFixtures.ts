// The server SpendingPage.test stands in for: its settings keys, rows and overview.

export const STORED_SECRET = 'sk-or-v1-stored-never-drawn';

export const KEYS = {
  cap: 'AURA_OPENROUTER_SERVICES_CAP_USD',
  management: 'AURA_OPENROUTER_MANAGEMENT_KEY',
  maxTokens: 'AURA_LLM_MAX_TOKENS',
  steps: 'AURA_LOOP_MAX_STEPS',
  wallclock: 'AURA_LOOP_MAX_WALLCLOCK_SEC',
  after: 'AURA_LOOP_BACKGROUND_AFTER_SEC',
} as const;

export function row(key: string, value: string, extra: Record<string, unknown> = {}) {
  return {
    key,
    label: key,
    kind: 'int',
    secret: false,
    value,
    has_value: value !== '',
    overridden: false,
    applied: 'live',
    ...extra,
  };
}

export interface Server {
  /** Each write, in order. */
  readonly puts: [string, unknown][];
  readonly deletes: string[];
  readonly rows: Map<string, ReturnType<typeof row>>;
  /** What answers instead of the usual, to any request. */
  answer: (url: string) => Promise<Response> | undefined;
}

export function json(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }));
}

export function overview() {
  const kpi = (metric: string, value: number) => ({
    metric,
    value,
    delta_percent: 20,
    series: [1, 2, 3],
  });
  return {
    kpis: [
      kpi('total_usage', 5.52),
      kpi('request_count', 3000),
      kpi('tokens_total', 52_100_000),
      kpi('cache_hit_rate', 0.515),
      kpi('blended_cost_per_million_tokens', 0.11),
    ],
    top_identities: [
      { identity_id: 'a', name: 'alice@example.com', masked_label: 'sk-or…61c', lifetime_spend: 9 },
    ],
    over_allocation: { triggered: true, sum_caps: 25, available: 20, uncapped_keys: 0 },
  };
}
