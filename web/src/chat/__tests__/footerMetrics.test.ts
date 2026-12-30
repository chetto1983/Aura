import { describe, expect, it } from 'vitest';
import {
  cacheHitPercent,
  contextPercent,
  formatTokens,
  gaugeTier,
  totalCompactionFailurePairs,
} from '../footerMetrics';

describe('footerMetrics (pure)', () => {
  it('cacheHitPercent guards /0 (promptTokens=0 → undefined, never NaN)', () => {
    expect(cacheHitPercent(0, 0)).toBeUndefined();
    expect(cacheHitPercent(50, 0)).toBeUndefined();
    expect(cacheHitPercent(50, 100)).toBe(50);
  });

  it('formatTokens compacts thousands / millions', () => {
    expect(formatTokens(900)).toBe('900');
    expect(formatTokens(42_000)).toBe('42k');
    expect(formatTokens(1500)).toBe('1.5k');
    expect(formatTokens(120_000)).toBe('120k');
    expect(formatTokens(1_500_000)).toBe('1.5M');
  });

  it('contextPercent clamps + guards a zero window', () => {
    expect(contextPercent(50, 0)).toBe(0);
    expect(contextPercent(50, 100)).toBe(50);
    expect(contextPercent(200, 100)).toBe(100);
    expect(contextPercent(-5, 100)).toBe(0);
  });

  it('a gauge is near from 70% and critical from 90%', () => {
    expect(gaugeTier(69)).toBe('normal');
    expect(gaugeTier(70)).toBe('near');
    expect(gaugeTier(90)).toBe('critical');
  });

  it('counts only the turns dropped for a summary that could not be used', () => {
    const event = (Action: string, PairsDropped: number) => ({ Action, PairsDropped });
    expect(
      totalCompactionFailurePairs([
        event('hard_drop_pairs', 7),
        event('compaction_failed_hard_drop', 2),
        event('compaction_failed_hard_drop', 3),
      ]),
    ).toBe(5);
    expect(totalCompactionFailurePairs([])).toBe(0);
  });
});
