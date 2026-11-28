import { describe, expect, it } from 'vitest';
import {
  addTurn,
  cacheHitPercent,
  contextPercent,
  formatCost,
  formatTokens,
  gaugeTier,
  isContextNearFull,
  isNoSpendTurn,
  seedSession,
  totalPairsDropped,
  type ConversationAggregate,
} from '../footerMetrics';
import type { TurnUsage } from '../sseAdapter';

const AGG: ConversationAggregate = {
  TotalInputTokens: 1000,
  TotalOutputTokens: 500,
  TotalCachedTokens: 400,
  TotalCostUSD: 0.05,
};

describe('footerMetrics (pure)', () => {
  it('cacheHitPercent guards /0 (promptTokens=0 → undefined, never NaN)', () => {
    expect(cacheHitPercent(0, 0)).toBeUndefined();
    expect(cacheHitPercent(50, 0)).toBeUndefined();
    expect(cacheHitPercent(50, 100)).toBe(50);
  });

  it('formatCost returns undefined when no cost is known (never $NaN)', () => {
    expect(formatCost(0, false)).toBeUndefined();
    expect(formatCost(Number.NaN, true)).toBeUndefined();
    expect(formatCost(0.0012, true)).toBe('$0.0012');
    expect(formatCost(2.5, true)).toBe('$2.50');
  });

  it('formatCost marks a total that leaves unpriced turns out as a lower bound', () => {
    expect(formatCost(0.0123, true, 2)).toBe('≥ $0.0123');
    expect(formatCost(2.5, true, 1)).toBe('≥ $2.50');
    expect(formatCost(0.0123, true, 0)).toBe('$0.0123');
    expect(formatCost(0, false, 3)).toBeUndefined();
  });

  it('seedSession carries the unpriced turns the stored total leaves out', () => {
    const pascal = seedSession({ ...AGG, UnpricedTurns: 2 });
    expect(pascal.unpricedTurns).toBe(2);
    expect(pascal.hasCost).toBe(true);
    const snake = seedSession({ total_cost_usd: 0, unpriced_turns: 3 });
    expect(snake.unpricedTurns).toBe(3);
    expect(snake.hasCost).toBe(false);
    expect(seedSession(AGG).unpricedTurns).toBe(0);
    const next = addTurn(pascal, {
      promptTokens: 1,
      contextTokens: 1,
      completionTokens: 1,
      cacheHitTokens: 0,
      costUsd: 0.01,
    });
    expect(next.unpricedTurns).toBe(2);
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

  it('isContextNearFull flips at the ≥85% threshold', () => {
    expect(isContextNearFull(69)).toBe(false);
    expect(isContextNearFull(70)).toBe(true);
    expect(gaugeTier(69)).toBe('normal');
    expect(gaugeTier(70)).toBe('near');
    expect(gaugeTier(90)).toBe('critical');
  });

  it('seedSession + addTurn accumulate without double-count', () => {
    const seed = seedSession(AGG);
    expect(seed.promptTokens).toBe(1000);
    expect(seed.hasCost).toBe(true);
    const turn: TurnUsage = {
      promptTokens: 200,
      contextTokens: 200,
      completionTokens: 100,
      cacheHitTokens: 50,
      costUsd: 0.01,
    };
    const next = addTurn(seed, turn);
    // session = seed + this ONE turn (the aggregate already holds prior turns).
    expect(next.promptTokens).toBe(1200);
    expect(next.completionTokens).toBe(600);
    expect(next.costUsd).toBeCloseTo(0.06);
  });

  it('seedSession with no aggregate is the empty session', () => {
    const seed = seedSession(undefined);
    expect(seed.promptTokens).toBe(0);
    expect(seed.hasCost).toBe(false);
  });

  it('seedSession accepts snake_case aggregate fields without producing NaN', () => {
    const seed = seedSession({
      total_input_tokens: 3200,
      total_output_tokens: 740,
      total_cached_tokens: 160,
      total_cost_usd: 0.0214,
    });
    expect(seed.promptTokens).toBe(3200);
    expect(seed.completionTokens).toBe(740);
    expect(seed.cacheHitTokens).toBe(160);
    expect(seed.costUsd).toBe(0.0214);
    expect(seed.hasCost).toBe(true);
  });

  it('addTurn latches hasCost only when a cost is present', () => {
    const seed = seedSession(undefined);
    const noCost = addTurn(seed, {
      promptTokens: 10,
      contextTokens: 10,
      completionTokens: 5,
      cacheHitTokens: 0,
    });
    expect(noCost.hasCost).toBe(false);
  });

  it('detects local no-spend turns without fabricating usage', () => {
    expect(
      isNoSpendTurn({
        promptTokens: 0,
        contextTokens: 0,
        completionTokens: 0,
        cacheHitTokens: 0,
      }),
    ).toBe(true);
    expect(
      isNoSpendTurn({
        promptTokens: 1,
        contextTokens: 1,
        completionTokens: 0,
        cacheHitTokens: 0,
      }),
    ).toBe(false);
  });

  it('totalPairsDropped sums the compaction events', () => {
    expect(totalPairsDropped([{ PairsDropped: 2 }, { PairsDropped: 3 }])).toBe(5);
    expect(totalPairsDropped([])).toBe(0);
  });
});
