// The figures of a chat as numbers: how full its context is, what part of it came from the cache,
// a count of tokens in few characters. Guarded so that nothing ever reads NaN.

/** Cache-hit percentage (0..100, rounded); undefined with no prompt to divide by. */
export function cacheHitPercent(cacheHitTokens: number, promptTokens: number): number | undefined {
  if (!Number.isFinite(cacheHitTokens) || !Number.isFinite(promptTokens) || promptTokens <= 0) {
    return undefined;
  }
  return Math.round((cacheHitTokens / promptTokens) * 100);
}

/** Compact token count: 42_000 → "42k", 1_500_000 → "1.5M", < 1000 verbatim. */
export function formatTokens(n: number): string {
  const value = Number.isFinite(n) && n > 0 ? n : 0;
  if (value < 1000) return String(Math.round(value));
  if (value < 1_000_000) {
    const k = value / 1000;
    return `${k >= 100 ? String(Math.round(k)) : trim1(k)}k`;
  }
  return `${trim1(value / 1_000_000)}M`;
}

function trim1(n: number): string {
  // One decimal, dropping a trailing ".0" (42.0k → 42k).
  return n.toFixed(1).replace(/\.0$/, '');
}

/** Fill percent (0..100, clamped) of used tokens vs the model window, /0-guarded. */
export function contextPercent(used: number, window: number): number {
  if (!Number.isFinite(used) || !Number.isFinite(window) || window <= 0) return 0;
  const pct = Math.round((used / window) * 100);
  return Math.min(100, Math.max(0, pct));
}

/** The two thresholds of a gauge that fills: the credit's (CreditPanel). */
export type GaugeTier = 'normal' | 'near' | 'critical';

export const CONTEXT_NEAR_FULL_PERCENT = 70;
export const CONTEXT_CRITICAL_PERCENT = 90;

export function gaugeTier(percent: number): GaugeTier {
  if (percent >= CONTEXT_CRITICAL_PERCENT) return 'critical';
  if (percent >= CONTEXT_NEAR_FULL_PERCENT) return 'near';
  return 'normal';
}

/** The turns dropped because a summary that was tried could not be used. */
export function totalCompactionFailurePairs(
  events: readonly { readonly Action: string; readonly PairsDropped: number }[],
): number {
  return events
    .filter((event) => event.Action === 'compaction_failed_hard_drop')
    .reduce((sum, e) => sum + (Number.isFinite(e.PairsDropped) ? e.PairsDropped : 0), 0);
}

// The default context window (matches internal/llm defaultContextWindow = 1_000_000), for a daemon
// that does not say its own.
export const DEFAULT_CONTEXT_WINDOW = 1_000_000;
