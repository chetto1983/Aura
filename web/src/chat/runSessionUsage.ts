import { useState } from 'react';
import { addTurn, type SessionTotals } from './footerMetrics';
import type { RunUsageEvent } from './runUsage';
import type { TurnUsage } from './sseAdapter';

interface RunSessionSnapshot {
  readonly conversationId: string;
  readonly seedReady: boolean;
  readonly seed: SessionTotals;
  readonly runId: number;
  readonly phase: RunUsageEvent['phase'];
  readonly usage: TurnUsage | undefined;
  readonly eventBaseline: SessionTotals | null | undefined;
  /** The run's turn is already in `baseline`: its usage is not added. */
  readonly counted: boolean;
  readonly committed: SessionTotals;
  readonly baseline: SessionTotals;
  readonly visible: SessionTotals;
}

export interface RunSessionBaselineEvent {
  readonly runId: number;
  readonly baseline: SessionTotals | null;
}

export function useRunSessionUsage(
  conversationId: string,
  seed: SessionTotals,
  seedReady: boolean,
  event: RunUsageEvent,
  baselineEvent?: RunSessionBaselineEvent,
): SessionTotals {
  const [snapshot, setSnapshot] = useState<RunSessionSnapshot>(() =>
    advanceRunSession(undefined, conversationId, seed, seedReady, event, baselineEvent),
  );
  const next = advanceRunSession(snapshot, conversationId, seed, seedReady, event, baselineEvent);
  if (next !== snapshot) {
    setSnapshot(next);
    return next.visible;
  }
  return snapshot.visible;
}

function advanceRunSession(
  previous: RunSessionSnapshot | undefined,
  conversationId: string,
  seed: SessionTotals,
  seedReady: boolean,
  event: RunUsageEvent,
  baselineEvent: RunSessionBaselineEvent | undefined,
): RunSessionSnapshot {
  const eventBaseline = baselineEvent?.runId === event.runId ? baselineEvent.baseline : undefined;
  if (
    previous?.conversationId === conversationId &&
    previous.seedReady === seedReady &&
    sameTotals(previous.seed, seed) &&
    previous.runId === event.runId &&
    previous.phase === event.phase &&
    sameUsage(previous.usage, event.usage) &&
    sameBaseline(previous.eventBaseline, eventBaseline)
  ) {
    return previous;
  }

  const sameConversation = previous?.conversationId === conversationId;
  const priorCommitted = sameConversation ? previous.committed : seedReady ? seed : emptySession();
  const committedSeed = seedReady ? maximumTotals(priorCommitted, seed) : priorCommitted;
  const sameRun = sameConversation && previous.runId === event.runId;
  const eventBaselineChanged = !sameRun || !sameBaseline(previous.eventBaseline, eventBaseline);
  // An instance that has followed this conversation keeps the turns it committed, which a late
  // baseline may miss. One that has not has only the server's totals, which may already hold the
  // run's turn: its usage adds to the figure read before the run, never to them.
  const baseline = eventBaselineChanged
    ? eventBaseline === undefined || eventBaseline === null
      ? committedSeed
      : sameConversation
        ? maximumTotals(priorCommitted, eventBaseline)
        : eventBaseline
    : eventBaseline === undefined && !previous.seedReady && seedReady
      ? seed
      : previous.baseline;
  // With no such figure, a finished run's turn is left to the server's totals.
  const counted = sameRun
    ? previous.counted
    : !sameConversation && seedReady && eventBaseline === null && event.phase === 'settled';

  if (event.phase === 'running') {
    const inProgress = event.usage === undefined ? baseline : addTurn(baseline, event.usage);
    return {
      conversationId,
      seedReady,
      seed,
      runId: event.runId,
      phase: event.phase,
      usage: event.usage,
      eventBaseline,
      counted,
      committed: committedSeed,
      baseline,
      visible: maximumTotals(committedSeed, inProgress),
    };
  }

  if (event.phase === 'settled') {
    const finalized =
      counted || event.usage === undefined ? baseline : addTurn(baseline, event.usage);
    const committed = maximumTotals(committedSeed, finalized);
    return {
      conversationId,
      seedReady,
      seed,
      runId: event.runId,
      phase: event.phase,
      usage: event.usage,
      eventBaseline,
      counted,
      committed,
      baseline,
      visible: committed,
    };
  }

  return {
    conversationId,
    seedReady,
    seed,
    runId: event.runId,
    phase: event.phase,
    usage: undefined,
    eventBaseline,
    counted,
    committed: committedSeed,
    baseline: committedSeed,
    visible: committedSeed,
  };
}

function emptySession(): SessionTotals {
  return {
    promptTokens: 0,
    completionTokens: 0,
    cacheHitTokens: 0,
    costUsd: 0,
    hasCost: false,
    unpricedTurns: 0,
  };
}

function maximumTotals(left: SessionTotals, right: SessionTotals): SessionTotals {
  return {
    promptTokens: Math.max(left.promptTokens, right.promptTokens),
    completionTokens: Math.max(left.completionTokens, right.completionTokens),
    cacheHitTokens: Math.max(left.cacheHitTokens, right.cacheHitTokens),
    costUsd: Math.max(left.costUsd, right.costUsd),
    hasCost: left.hasCost || right.hasCost,
    unpricedTurns: Math.max(left.unpricedTurns, right.unpricedTurns),
  };
}

function sameTotals(left: SessionTotals, right: SessionTotals): boolean {
  return (
    left.promptTokens === right.promptTokens &&
    left.completionTokens === right.completionTokens &&
    left.cacheHitTokens === right.cacheHitTokens &&
    left.costUsd === right.costUsd &&
    left.hasCost === right.hasCost &&
    left.unpricedTurns === right.unpricedTurns
  );
}

function sameUsage(left: TurnUsage | undefined, right: TurnUsage | undefined): boolean {
  return (
    left === right ||
    (left?.promptTokens === right?.promptTokens &&
      left?.completionTokens === right?.completionTokens &&
      left?.cacheHitTokens === right?.cacheHitTokens &&
      left?.costUsd === right?.costUsd)
  );
}

function sameBaseline(
  left: SessionTotals | null | undefined,
  right: SessionTotals | null | undefined,
): boolean {
  return left === right || (left !== null && right !== null && sameOptionalTotals(left, right));
}

function sameOptionalTotals(
  left: SessionTotals | undefined,
  right: SessionTotals | undefined,
): boolean {
  return left === undefined || right === undefined ? left === right : sameTotals(left, right);
}
