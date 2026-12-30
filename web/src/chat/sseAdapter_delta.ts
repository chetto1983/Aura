import type { JSONPatchOp } from './sseAdapter_frames';

// sseAdapter_delta — what a STATE_DELTA marks beside the usage figures, which the cockpit reads
// from the stored chat instead. Pure functions over JSONPatch ops; depends only on the leaf
// sseAdapter_frames module. Re-exported through the sseAdapter barrel.

/** The tool_call_id a STATE_DELTA marks (Pitfall 2 — tool-result, never prose). */
export function toolCallIdFromDelta(ops: readonly JSONPatchOp[]): string | undefined {
  const marker = ops.find((o) => o.path === '/tool_call_id');
  if (marker === undefined) return undefined;
  return typeof marker.value === 'string' ? marker.value : undefined;
}

// ---------------------------------------------------------------------------
// Budget trip — the terminal STATE_DELTA's limit_hit / steps_consumed (amendment
// #188). The daemon has always sent it; nothing read it, so a turn cut at the step
// cap looked like a finished answer.
// ---------------------------------------------------------------------------

export interface BudgetLimit {
  /** "max_steps" | "wallclock" | "dedup" — the agent's own reason vocabulary. */
  readonly reason: string;
  readonly stepsConsumed: number;
}

/** The budget trip a STATE_DELTA carries, or undefined when it carries none. */
export function budgetLimitFromStateDelta(ops: readonly JSONPatchOp[]): BudgetLimit | undefined {
  const byPath = new Map(ops.map((o) => [o.path, o.value]));
  const reason = byPath.get('/limit_hit');
  if (typeof reason !== 'string' || reason === '') return undefined;
  return { reason, stepsConsumed: Number(byPath.get('/steps_consumed') ?? 0) };
}
