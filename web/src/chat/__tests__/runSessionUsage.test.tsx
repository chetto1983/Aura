import { renderHook } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { SessionTotals } from '../footerMetrics';
import { useRunSessionUsage, type RunSessionBaselineEvent } from '../runSessionUsage';
import type { RunUsageEvent } from '../runUsage';

// A line mounted after a run has already reported: on coming back to the chat, or across a
// breakpoint. It has followed none of it, and the conversation's totals may already hold the turn.

const totals = (promptTokens: number): SessionTotals => ({
  promptTokens,
  completionTokens: 0,
  cacheHitTokens: 0,
  costUsd: 0,
  hasCost: false,
  unpricedTurns: 0,
});
const TURN = { promptTokens: 100, contextTokens: 100, completionTokens: 0, cacheHitTokens: 0 };
const BEFORE = totals(1000);
const AFTER = totals(1100);

function mounted(
  seed: SessionTotals,
  phase: RunUsageEvent['phase'],
  baseline: RunSessionBaselineEvent['baseline'],
) {
  return renderHook(
    (props: { readonly seed: SessionTotals }) =>
      useRunSessionUsage(
        'c-1',
        props.seed,
        true,
        { runId: 1, phase, usage: TURN },
        { runId: 1, baseline },
      ),
    { initialProps: { seed } },
  );
}

describe('useRunSessionUsage mounted after the run reported', () => {
  it.each(['settled', 'running'] as const)(
    'does not count a %s turn the totals already hold',
    (phase) => {
      expect(mounted(AFTER, phase, BEFORE).result.current.promptTokens).toBe(1100);
    },
  );

  it('adds the turn to totals read before it', () => {
    const view = mounted(BEFORE, 'settled', BEFORE);
    expect(view.result.current.promptTokens).toBe(1100);
    view.rerender({ seed: AFTER });
    expect(view.result.current.promptTokens).toBe(1100);
  });

  // With no figure from before the run, only the server knows whether the totals hold the turn.
  it('shows the totals alone when the run had no baseline, and follows their next read', () => {
    const view = mounted(AFTER, 'settled', null);
    expect(view.result.current.promptTokens).toBe(1100);
    view.rerender({ seed: totals(1200) });
    expect(view.result.current.promptTokens).toBe(1200);
  });
});
