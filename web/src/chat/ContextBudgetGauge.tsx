import { useTranslation } from 'react-i18next';
import { useConversationRotEvents } from '../conversations/useConversations';
import {
  CONTEXT_CRITICAL_PERCENT,
  CONTEXT_NEAR_FULL_PERCENT,
  contextPercent,
  formatTokens,
  gaugeTier,
  totalCompactionFailurePairs,
  totalPairsDropped,
} from './footerMetrics';

// ContextBudgetGauge (D-11/D-12) shows tokens-in-context vs the model window as a
// fill bar — "{{used}} / {{window}} · {{percent}}%". The used level rides the live
// STATE_DELTA prompt_tokens (already on the wire, no new route). The fill is the
// reserved accent (UI-SPEC accent item 7) below the near-full threshold, switching
// to `warning` at ≥85%. A microcompact event from GET /api/conversations/{id}/
// rot-events (pairs_dropped) renders the "Compacted N older turns" marker so the
// operator sees BOTH fullness and why older context dropped.
//
// This is a runtime instrument, NOT a typed display — it is kept entirely off the
// Phase-26 typed-display namespace (no payload-type routing).

export interface ContextBudgetGaugeProps {
  /** Tokens-in-context (live STATE_DELTA prompt_tokens of the latest turn). */
  readonly usedTokens: number;
  /** The model context window (DeepSeek-V4 default 1,000,000; AppShell may override). */
  readonly windowTokens: number;
  /** The open conversation; drives the rot-events read for the compaction marker. */
  readonly conversationId: string;
  /** The footer's phone form: a column two lines high. */
  readonly compact?: boolean;
}

export function ContextBudgetGauge({
  usedTokens,
  windowTokens,
  conversationId,
  compact = false,
}: ContextBudgetGaugeProps) {
  const { t } = useTranslation();
  const { data: rotEvents } = useConversationRotEvents(conversationId);
  const percent = contextPercent(usedTokens, windowTokens);
  const tier = gaugeTier(percent);
  const dropped = totalPairsDropped(rotEvents ?? []);
  const failedDrop = totalCompactionFailurePairs(rotEvents ?? []);
  const fillClass =
    tier === 'critical' ? 'bg-danger' : tier === 'near' ? 'bg-warning' : 'bg-accent';

  // The fill bar. role=progressbar + aria-valuenow carry the meaning so the colour is decorative
  // only (WCAG 1.4.1). motion-reduce disables the fill transition (UI-SPEC reduced-motion).
  const bar = (
    <div
      role="progressbar"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={percent}
      aria-label={t('footer.contextLabel', {
        near: CONTEXT_NEAR_FULL_PERCENT,
        critical: CONTEXT_CRITICAL_PERCENT,
      })}
      className={`w-full overflow-hidden rounded-full bg-surface-2 ${compact ? 'h-0.5' : 'h-1.5'}`}
    >
      <div
        className={`h-full rounded-full transition-[width] motion-reduce:transition-none ${fillClass}`}
        style={{ width: `${String(percent)}%` }}
      />
    </div>
  );
  const lost = failedDrop > 0 ? failedDrop : dropped;
  const compactionWords = t(failedDrop > 0 ? 'footer.compactionFailed' : 'footer.compacted', {
    count: lost,
  });
  const compactionTone = failedDrop > 0 ? 'text-danger' : 'text-text-muted';
  const figures = { used: formatTokens(usedTokens), window: formatTokens(windowTokens) };

  if (compact) {
    return (
      <div className="flex flex-col text-[0.75rem] whitespace-nowrap">
        <span className="flex items-baseline gap-1 text-text-faint">
          {t('footer.context')}
          <span className="font-mono text-text">{percent}%</span>
        </span>
        <span className="font-mono text-text-muted">
          {figures.used} / {figures.window}
          {/* No third row: the count here, the sentence for a screen reader. */}
          {dropped > 0 ? (
            <>
              <span aria-hidden="true" title={compactionWords} className={compactionTone}>
                {' '}
                ↺{lost}
              </span>
              <span className="sr-only">{compactionWords}</span>
            </>
          ) : null}
        </span>
        {bar}
      </div>
    );
  }
  return (
    <div className="flex min-w-[10rem] flex-col gap-1">
      <div className="flex items-baseline justify-between gap-2">
        <span className="text-[0.75rem] font-medium uppercase tracking-wider text-text-faint">
          {t('footer.context')}
        </span>
        <span className="font-mono text-xs text-text">
          {t('footer.gaugeValue', { ...figures, percent })}
        </span>
      </div>
      {bar}
      {dropped > 0 ? (
        <p className={`font-mono text-[0.75rem] ${compactionTone}`}>{compactionWords}</p>
      ) : null}
    </div>
  );
}
